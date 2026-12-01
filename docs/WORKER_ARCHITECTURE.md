# Worker Architecture and Deployment Flow

This document describes how the LaunchBay worker system functions, including the complete deployment lifecycle from creation to completion.

## Table of Contents
- [Overview](#overview)
- [Core Components](#core-components)
- [Queue Systems](#queue-systems)
- [Worker Types](#worker-types)
- [Deployment Flow](#deployment-flow)
- [Deploy Cancellation](#deploy-cancellation)
- [Step Execution Flow](#step-execution-flow)
- [Variable Rendering](#variable-rendering)
- [Error Handling](#error-handling)
- [Satellite Integration](#satellite-integration)

## Overview

LaunchBay uses a worker-based architecture to process deployments asynchronously. The system separates API requests from job execution, allowing for scalable, reliable deployment processing.

**Architecture Pattern:**
- **API Server**: Receives HTTP requests, creates deploy records, enqueues jobs
- **Worker Process**: Processes jobs from the queue, executes deployment steps
- **Database**: Shared state between API and workers (PostgreSQL)
- **Queue**: Job queue for async processing (River + PostgreSQL)
- **Message Bus**: Real-time communication with satellites (NATS)

## Core Components

### 1. Main Worker Process (`cmd/worker/main.go`)

The worker process is responsible for:
- Initializing database connections
- Setting up repositories and services
- Creating worker instances
- Starting the River queue system
- Listening for jobs and executing them
- Graceful shutdown handling

**Key Initialization Steps:**
1. Load configuration
2. Connect to PostgreSQL database
3. Initialize repositories (deploy, satellite, step, etc.)
4. Create service instances (deploy service, schema service)
5. Initialize NATS for satellite broadcasts
6. Create worker instances
7. Start River queue workers
8. Wait for shutdown signal

### 2. Repository Layer

Repositories provide data access abstractions:
- `DeployRepository`: CRUD operations for deploys
- `DeployStepRepository`: CRUD operations for deploy steps
- `SatelliteRepository`: Satellite management
- `SatelliteJobRepository`: Satellite job tracking
- `StepTypeRegistryRepository`: Step type definitions
- `ApplicationCurrentVersionRepository`: Current version tracking

### 3. Service Layer

Services contain business logic:
- `DeployService`: Deploy lifecycle management, implements `DeployCompletionService`
- `StepSequenceSchemaService`: Step sequence validation
- `StepTypeRegistryService`: Step type management

### 4. Queue System

**River Queue** (PostgreSQL-based):
- Job persistence and reliability
- At-least-once delivery guarantee
- Retry logic with exponential backoff
- Job scheduling and delays
- Worker pool management

**NATS Messaging**:
- Real-time satellite communication
- Broadcast messages to all API instances
- Lightweight pub/sub for websocket notifications

## Queue Systems

### River Queue

River is used for durable job processing:

**Job Types:**
1. `initialize_deploy` - Set up deployment steps
2. `execute_step` - Execute individual deployment steps
3. `deploy` - Legacy deploy job (deprecated in favor of initialize_deploy)

**Features:**
- Jobs are stored in PostgreSQL
- Automatic retries on failure
- Job snoozing for wait operations
- Unique job constraints (prevent duplicates)
- Scheduled execution

**Configuration:**
- Uses separate PostgreSQL connection
- Worker pool size: configurable
- Poll interval: 1 second (default)
- Scheduler interval: 5 seconds (non-configurable)

### NATS Messaging

NATS is used for real-time communication:

**Use Cases:**
- Satellite job broadcasts to all API instances
- WebSocket notifications about deployment progress
- Lightweight, non-durable messaging

**Topics:**
- `satellite.broadcast` - Satellite status updates

## Worker Types

### 1. InitializeDeployWorker (`internal/queue/initialize_deploy_worker.go`)

**Purpose**: Prepare a deployment for execution by parsing the step sequence and creating individual step records.

**Responsibilities:**
1. Load deploy and application data
2. Validate step sequence definition against JSON schema
3. Parse step sequence into executable hooks
4. Create `DeployStep` records for each step in the sequence
5. Initialize hook statuses (`pending`, `running`, `success`, `failure`, `skipped`)
6. Enqueue the first step for execution

**Input:** `InitializeDeployJobArgs`
```go
{
    DeployID: "uuid-string"
}
```

**Process Flow:**
1. Parse deploy UUID
2. Load deploy with application relation
3. Check if application has step sequence definition
4. If no definition → mark deploy as success immediately
5. Load organization for schema validation
6. Validate step sequence against schema
7. Parse step sequence JSON into structured format
8. Extract hooks for deploy method (`pre`, `execute`, `post`, `onFailure`)
9. Store parsed step sequence in deploy record
10. Initialize hook statuses map
11. Create `DeployStep` records for each step in each hook
12. Find first non-empty hook
13. If no executable hooks → mark deploy as success
14. Otherwise → enqueue first step via `InsertExecuteStepJob`

**Outputs:**
- Updated deploy record with hook statuses
- Multiple `DeployStep` records in database
- One `execute_step` job in River queue

**Error Handling:**
- Invalid step sequence → job fails, deploy remains in `pending` state
- Schema validation failure → job fails with descriptive error
- No first step found → job fails

### 2. ExecuteStepWorker (`internal/queue/execute_step_worker.go`)

**Purpose**: Execute a single deployment step and manage the sequential flow of steps.

**Responsibilities:**
1. Execute the step using appropriate step executor
2. Handle wait/delay steps (using job snoozing)
3. Handle satellite-based steps (external execution)
4. Update step status (running → success/failure)
5. Handle step failures (trigger onFailure hook)
6. Determine and enqueue next step
7. Mark deploy as complete when all steps finish

**Input:** `ExecuteStepJobArgs`
```go
{
    DeployID:   "uuid-string",
    StepID:     "uuid-string",
    HookName:   "pre|execute|post|onFailure",
    StepIndex:  0  // Index within the hook
}
```

**Process Flow:**
1. Parse UUIDs
2. Load deploy and step records
3. Extract organization ID from deploy edges
4. Update deploy status to "running" (if first step overall)
5. Update hook status to "running" (if first step in hook)
6. Check if step is already running (retry after wait)
7. Mark step as started (if not already running)
8. Execute step using `StepExecutor.Execute()`
9. Handle execution results:
   - **Waiting** → Snooze job, reschedule for later
   - **Pending Satellite** → Set up satellite job, wait for callback
   - **Success** → Mark complete, proceed to next step
   - **Failure** → Mark failed, trigger failure handling

**Step Execution Results:**
```go
type StepResult {
    Success       bool
    Output        string
    Error         error
    Waiting       bool        // Step needs to wait (stdlib.wait, polling)
    WaitDuration  float64     // Seconds to wait
    PendingSatellite  bool        // Step delegated to satellite
    ExternalID    *string     // External reference (e.g., GitHub Actions run ID)
}
```

**Wait Mechanism:**
- Uses River's `JobSnooze()` to reschedule the same job
- Doesn't count against retry attempts
- Preserves `ExternalID` for polling async operations
- Scheduler polls every 5 seconds, so actual wait = requested + up to 5s

**Success Flow:**
1. Mark step as success
2. Check if more steps in current hook
3. If more steps → enqueue next step in hook
4. If hook complete → mark hook as success
5. Check if more hooks to execute
6. If more hooks → enqueue first step of next hook
7. If all hooks complete → mark deploy as success (via `DeployCompletionService`)

**Failure Flow:**
1. Mark step as failed
2. Mark current hook as failed
3. Check for `onFailure` hook
4. If `onFailure` exists and not already running → enqueue first `onFailure` step
5. If no `onFailure` → mark deploy as failed

**Error Handling:**
- Step execution failure → triggers onFailure hook
- No next step found → marks deploy complete
- Satellite setup failure → marks step as failed

### 3. DeployWorker (`internal/queue/deploy_worker.go`)

**Purpose**: Legacy worker for backward compatibility (deprecated).

**Status**: Being phased out in favor of `InitializeDeployWorker`

## Deployment Flow

Here's the complete step-by-step flow when a deployment is created:

### Phase 1: API Request (Synchronous)

**Location**: `internal/handler/deploy.go:Create()`

1. **HTTP POST** to `/api/v1/organizations/{org}/application-groups/{group}/applications/{app}/versions/{version}/deploys`
   - Body contains `targets` (dimension values) and `variables`

2. **Request Handler** (`DeployHandler.Create`):
   ```
   ├─ Validate inputs
   ├─ Check if preflight mode
   └─ Call DeployService.Create()
   ```

3. **Service Layer** (`internal/service/deploy.go:Create()`):
   ```
   ├─ Validate organization hierarchy (org → app group → app → version)
   ├─ Load application with dimension group
   ├─ Validate targets against dimension rules
   ├─ Check for conflicting deploys (same targets already executing)
   ├─ Create Deploy record in database (via DeployRepository.Create)
   │  ├─ Status: "pending"
   │  ├─ Targets: dimension combination (e.g., {env: "dev", region: "us"})
   │  ├─ Variables: targets copied to variables map for template rendering
   │  └─ Relations: version, application
   ├─ Insert "initialize_deploy" job into River queue
   └─ Return deploy response (201 Created)
   ```

4. **Response**: Deploy created with status `pending`

### Phase 2: Deploy Initialization (Asynchronous)

**Location**: `internal/queue/initialize_deploy_worker.go:Work()`

5. **River Queue** picks up `initialize_deploy` job

6. **InitializeDeployWorker.Work()**:
   ```
   ├─ Load deploy with application
   ├─ Check for step sequence definition
   │  └─ If none → mark deploy as success, DONE
   ├─ Load organization for validation
   ├─ Validate step sequence against JSON schema
   ├─ Parse step sequence definition
   │  ├─ Extract "deploy" method
   │  ├─ Get hooks: pre, execute, post, onFailure
   │  └─ Parse each hook's steps
   ├─ Store parsed sequence in deploy record
   ├─ Initialize hook statuses
   │  ├─ "pending" for hooks with steps
   │  └─ "skipped" for hooks without steps
   ├─ Create DeployStep records
   │  ├─ For each hook (pre, execute, post)
   │  │  └─ For each step in hook
   │  │     ├─ Create DeployStep record
   │  │     ├─ Store: hook_name, step_index, step_type, config
   │  │     └─ Status: "pending"
   │  └─ Also create steps for onFailure hook
   ├─ Find first hook with steps
   ├─ Get first step of first hook
   └─ Insert "execute_step" job for first step
   ```

7. **Database State After Initialization**:
   - Deploy: `status="pending"`, `hook_statuses={"pre":"pending","execute":"pending","post":"pending"}`
   - DeploySteps: Multiple records, all `status="pending"`
   - River Queue: One `execute_step` job for first step

### Phase 3: Step Execution (Asynchronous, Sequential)

**Location**: `internal/queue/execute_step_worker.go:Work()`

8. **River Queue** picks up first `execute_step` job

9. **ExecuteStepWorker.Work()** - First Step:
   ```
   ├─ Load deploy and step
   ├─ If first step overall (pre, index 0)
   │  └─ Update deploy status: "pending" → "running"
   ├─ If first step in hook
   │  └─ Update hook status: "pending" → "running"
   ├─ Mark step as started: "pending" → "running"
   ├─ Execute step via StepExecutor (internal/execution/executor.go:81)
   │  ├─ Load step type from registry (if external)
   │  ├─ Render template variables in step config using Pongo2
   │  │  ├─ Variables are the deploy's namespaced template variables (target.*, version.*, deploy.*, vars.*)
   │  │  ├─ Each string value in the config is rendered as its own template
   │  │  ├─ Example: "{{ target.env }}" → "prod", "{{ target.region }}" → "us-east"
   │  │  └─ Rendered config passed to step handler
   │  ├─ Execute based on step type:
   │  │  ├─ stdlib.log → Log message (with rendered variables)
   │  │  ├─ stdlib.wait → Return wait result
   │  │  ├─ stdlib.githubactions → Trigger workflow (with rendered inputs)
   │  │  └─ External type → Set up satellite job
   │  └─ Return StepResult
   ├─ Handle result:
   │  ├─ If Waiting → JobSnooze(duration), reschedule this job
   │  ├─ If PendingSatellite → Create satellite job, wait for callback
   │  ├─ If Success → Continue to next step
   │  └─ If Failure → Trigger failure handling
   └─ [Assuming success] Find and enqueue next step
   ```

10. **Next Step Determination** (`handleStepSuccess`):
    ```
    ├─ Check if more steps in current hook
    ├─ If yes:
    │  └─ Insert execute_step job for next step in hook
    ├─ If no (hook complete):
    │  ├─ Mark current hook as "success"
    │  ├─ Find next hook with steps
    │  ├─ If next hook exists:
    │  │  └─ Insert execute_step job for first step of next hook
    │  └─ If no more hooks:
    │     └─ Mark deploy as complete
    ```

11. **Repeat** step 8-10 for each subsequent step

### Phase 4: Deploy Completion

**Location**: `internal/service/deploy.go:MarkDeploySuccess()`

12. **All Steps Complete**:
    ```
    ├─ ExecuteStepWorker determines no more steps
    ├─ Calls DeployCompletionService.MarkDeploySuccess()
    │  ├─ Update deploy status: "running" → "success"
    │  ├─ Set finished timestamp
    │  ├─ Publish status update to NATS for WebSocket clients
    │  ├─ Load application and version
    │  ├─ Call ApplicationCurrentVersionRepository.UpsertCurrentVersion()
    │  │  ├─ Create or update current version record
    │  │  ├─ Dimension combination → version mapping
    │  │  └─ This makes the version "current" for these dimensions
    │  └─ Return success
    └─ Job complete
    ```

13. **Final Database State**:
    - Deploy: `status="success"`, all hooks `"success"`
    - DeploySteps: All steps `status="success"`
    - ApplicationCurrentVersion: Updated with new version
    - River Queue: No pending jobs for this deploy

### Deploy Status Progression

```
                                    ┌─────────────┐
                                    │   pending   │
                                    └──────┬──────┘
                                           │
              ┌────────────────────────────┼────────────────────────────┐
              │                            │                            │
              │ (soft cancel)              │ (hard cancel)              │ (first step starts)
              ▼                            ▼                            ▼
       ┌─────────────┐              ┌─────────────┐              ┌─────────────┐
       │ cancelling  │              │  cancelled  │              │   running   │
       └──────┬──────┘              └─────────────┘              └──────┬──────┘
              │                                                         │
              │ (worker processes)                    ┌─────────────────┼─────────────────┐
              ▼                                       │                 │                 │
       ┌─────────────┐                         (all steps     (step fails,      (soft/hard cancel)
       │  cancelled  │                          succeed)     onFailure runs)           │
       └─────────────┘                                │                 │               │
                                                      ▼                 ▼               ▼
                                               ┌─────────────┐  ┌─────────────┐  ┌─────────────┐
                                               │   success   │  │   failure   │  │cancelling/  │
                                               └─────────────┘  └─────────────┘  │ cancelled   │
                                                                                 └─────────────┘
```

**Status Definitions:**
- `pending`: Deploy created, waiting for initialization
- `running`: Deploy is actively executing steps
- `success`: All steps completed successfully
- `failure`: A step failed (after onFailure hook completed, if present)
- `cancelling`: Soft cancellation initiated, workers will complete gracefully
- `cancelled`: Deploy has been cancelled (either soft or hard)

### Deployment Timeline Example

For an application with this step sequence:
```yaml
deploy:
  hooks:
    pre:
      steps:
        - type: stdlib.log
          spec: {message: "Starting deployment"}
    execute:
      steps:
        - type: stdlib.githubactions
          spec: {workflow: "deploy.yml"}
    post:
      steps:
        - type: stdlib.log
          spec: {message: "Deployment complete"}
```

**Timeline:**
1. **T+0s**: HTTP POST create deploy → Response 201 Created (status: pending)
2. **T+1s**: InitializeDeployWorker creates 3 DeploySteps, enqueues first
3. **T+2s**: ExecuteStepWorker runs pre step 0 (stdlib.log) → success, enqueues execute
4. **T+3s**: ExecuteStepWorker runs execute step 0 (stdlib.githubactions) → triggers workflow, waits
5. **T+300s**: GitHub Actions completes, worker polls, detects completion
6. **T+301s**: Execute step marked success, post step enqueued
7. **T+302s**: ExecuteStepWorker runs post step 0 (stdlib.log) → success
8. **T+303s**: All complete, deploy marked success, current version updated

## Deploy Cancellation

LaunchBay supports cancelling in-progress deployments through two modes: **soft** and **hard** cancellation.

### Cancellation Modes

#### Soft Cancellation

Soft cancellation gracefully stops a deployment by allowing the currently executing step to complete before stopping.

**API Endpoint:**
```
POST /api/v1/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}/cancel
Body: {"mode": "soft"}
```

**Flow:**
```
1. API receives cancel request
├─ Validate deploy can be cancelled (status must be "pending" or "running")
├─ Set deploy status: "pending"/"running" → "cancelling"
├─ Publish status update to NATS for WebSocket clients
└─ Return updated deploy

2. Workers detect "cancelling" status
├─ InitializeDeployWorker (if deploy in pending/initializing):
│  ├─ Mark remaining steps as skipped
│  ├─ Set deploy status to "cancelled"
│  └─ Publish cancellation complete notification
│
└─ ExecuteStepWorker (if deploy is running):
   ├─ Current step continues to completion
   ├─ After step completes, check deploy status
   ├─ If "cancelling": mark remaining steps as skipped
   ├─ Set deploy status to "cancelled"
   └─ Publish cancellation complete notification
```

**Characteristics:**
- Currently executing step finishes normally
- No data loss or partial execution
- Graceful shutdown
- Recommended for most use cases

#### Hard Cancellation

Hard cancellation immediately stops all work, including running satellite jobs.

**API Endpoint:**
```
POST /api/v1/organizations/{org_id}/application-groups/{app_group_id}/applications/{application_id}/deploys/{deploy_id}/cancel
Body: {"mode": "hard"}
```

**Flow:**
```
1. API receives cancel request
├─ Validate deploy can be cancelled (status must be "pending" or "running")
├─ Cancel all River queue jobs for this deploy
├─ Find all running satellite jobs for this deploy
│  ├─ Send cancel command to each satellite via NATS
│  └─ Mark satellite jobs as "cancelled" in database
├─ Mark all remaining pending steps as "skipped"
├─ Set deploy status directly to "cancelled" (skips "cancelling" state)
├─ Set finished timestamp
├─ Publish status update to NATS
└─ Return updated deploy
```

**Characteristics:**
- Immediate termination
- Running satellite jobs receive cancel signal
- May leave work in incomplete state
- Use when immediate stop is required

### Cancellation Handling in Workers

#### InitializeDeployWorker (`internal/queue/initialize_deploy_worker.go`)

At the start of `Work()`:
```go
// Check if deploy has been cancelled before initialization
if deploy.Status == StatusCancelled {
    return nil // Skip initialization
}

// Check if deploy is being cancelled (soft cancel)
if deploy.Status == StatusCancelling {
    deployStepRepo.MarkRemainingAsSkipped(ctx, deploy.ID)
    deployRepo.SetCancelled(ctx, deploy.ID)
    // Publish notification
    return nil
}
```

#### ExecuteStepWorker (`internal/queue/execute_step_worker.go`)

At the start of `Work()`:
```go
// Check if deploy already failed
if deploy.Status == StatusFailure {
    return nil
}

// Check if deploy already cancelled
if deploy.Status == StatusCancelled {
    return nil
}

// Check if deploy is being cancelled (soft cancel)
if deploy.Status == StatusCancelling {
    deployStepRepo.MarkRemainingAsSkipped(ctx, deploy.ID)
    deployRepo.SetCancelled(ctx, deploy.ID)
    // Publish notification
    return nil
}
```

The worker also checks cancellation status:
- Before enqueueing onFailure hook steps
- Before enqueueing steps for the next hook
- Using `checkDeployCancelled()` helper method

### Repository Methods

**`DeployRepository.SetCancelling()`** (`internal/repository/deploy.go`)
- Sets deploy status to `cancelling`
- Used by soft cancel

**`DeployRepository.SetCancelled()`** (`internal/repository/deploy.go`)
- Sets deploy status to `cancelled`
- Sets finished timestamp
- Used by both soft (via workers) and hard cancel (via service)

**`DeployStepRepository.MarkRemainingAsSkipped()`** (`internal/repository/deploystep.go`)
- Marks all pending steps as `skipped`
- Returns count of steps marked

### Cancellation Timeline Examples

**Soft Cancel During Step Execution:**
```
T+0s:   Cancel request received (mode: soft)
T+0s:   Deploy status: running → cancelling
T+5s:   Current step completes normally
T+5s:   Worker detects "cancelling" status
T+5s:   Remaining 3 steps marked as skipped
T+5s:   Deploy status: cancelling → cancelled
```

**Hard Cancel During Satellite Job:**
```
T+0s:   Cancel request received (mode: hard)
T+0s:   River jobs cancelled
T+0s:   Cancel message sent to satellite
T+0s:   Satellite job marked as cancelled
T+0s:   Remaining steps marked as skipped
T+0s:   Deploy status: running → cancelled
```

### Important Notes

1. **Cancellation Preconditions**: Only deploys with status `pending` or `running` can be cancelled
2. **No Rollback**: Cancellation does not roll back completed steps
3. **onFailure Hook**: Cancellation does NOT trigger the onFailure hook (that's only for step failures)
4. **Idempotency**: Workers safely handle already-cancelled deploys
5. **WebSocket Notifications**: Status changes are published to NATS for real-time UI updates

## Step Execution Flow

### Step Executor (`internal/execution/step_executor.go`)

The StepExecutor is responsible for actually running a step:

**Built-in Step Types:**

1. **stdlib.log**
   - Logs a message
   - Always succeeds immediately
   - Returns log message as output

2. **stdlib.wait**
   - Waits for specified seconds
   - Uses job snoozing mechanism
   - First execution: returns `Waiting=true, WaitDuration=X`
   - After snooze: returns `Success=true`

3. **stdlib.githubactions**
   - Triggers GitHub Actions workflow
   - Uses GitHub App authentication
   - First execution: triggers workflow, returns `Waiting=true, ExternalID=run_id`
   - Polling: checks workflow status until complete
   - Returns workflow conclusion as success/failure

4. **External Step Types** (from registry)
   - Loaded from StepTypeRegistry
   - Delegated to satellites for execution
   - Returns `PendingSatellite=true`
   - Satellite executes and reports back

**Template Variables:**

Steps can use template variables in their config:
```yaml
spec:
  message: "Deploying to {{ target.environment }} in {{ target.region }}"
```

Variables are resolved from deploy's `variables` field using Pongo2 templates (Django/Jinja2-style syntax).

**Variable Resolution Process:**

1. **Variable Creation** (`internal/service/deploy.go`, `deployService.Create`):
   - When a deploy is created, the service assembles the template variables,
     each under its namespace (`templatevar.DeployContext`): `target` (the
     `targets` map of dimension values), `version` (`name`, `metadata`,
     `artifacts`), `deploy` (`previous_version`, `deployed_by`) and `vars`
     (target variables)
   - Example: `targets: {env: "dev", region: "us"}` contributes `target: {env: "dev", region: "us"}`
   - The result is stored in the deploy record's `variables` field; the
     repository only persists what it is handed
   - See `docs/step-sequences.md` for the full set
   - A deploy created before namespaces keeps the flat map it was created
     with, and its stored step configs still use the flat names

2. **Template Rendering** (`internal/util/render_template.go`, `util.RenderTemplates`):
   - During step execution, `util.RenderTemplates` is called
   - Each string value of the step config is rendered on its own by Pongo2
     with the variables as its context
   - Template syntax: `{{ target.env }}`. Go-style `{{.target.env}}` is a
     parse error here and fails the step
   - All string values in the config are processed for templates
   - The rendered config is then passed to the step handler

3. **Execution Context** (`internal/execution/executor.go:81`):
   - Variables passed to `Execute()` method contain deploy's `variables` map
   - This includes the dimension values, under `target`
   - External step types and stdlib steps receive the same rendered config

**Example Template Rendering:**

Original step config:
```json
{
  "message": "Deploying version {{ version.name }} to {{ target.env }} in {{ target.region }}",
  "url": "https://{{ target.env }}.example.com"
}
```

With variables: `{target: {env: "prod", region: "us-east"}, version: {name: "1.2.3", ...}, ...}`

Rendered config:
```json
{
  "message": "Deploying version 1.2.3 to prod in us-east",
  "url": "https://prod.example.com"
}
```

**Execution Context:**
- Organization ID (for loading step types)
- Step type (identifies what to execute)
- Step config (spec from step sequence)
- Variables (from deploy + dimension targets)
- Previous external ID (for polling retries)

## Variable Rendering

Variable rendering allows step configurations to dynamically reference deployment context such as target environments, regions, and other dimension values.

### When Variables Are Created

**Location:** `internal/service/deploy.go` (`deployService.Create`), laid out by `internal/templatevar`

When a deploy is created, its template variables are assembled, each source under its own namespace, and stored in the deploy's `variables` field:

**Example:**
- Deploy targets: `{env: "prod", region: "us-east"}`
- Variables stored: `{target: {env: "prod", region: "us-east"}, version: {name: "1.2.3", metadata: {}, artifacts: {}}, deploy: {previous_version: "", deployed_by: "alice"}, vars: {}}`

These variables are persisted in the deploy record and available throughout the entire deployment lifecycle.

### When Variables Are Rendered

**Location:** `internal/execution/executor.go:145-153`

Variables are rendered **during step execution**, just before the step handler is invoked:

1. **Step Config Preparation**: The step's configuration (from the step sequence definition) is loaded
2. **Template Rendering**: `util.RenderTemplates()` is called with:
   - Step config (contains template strings)
   - Variables map (from deploy record)
3. **Rendering Process**:
   - Each string value in the config is rendered on its own by Pongo2
   - All template expressions are replaced with variable values; keys, numbers
     and booleans are left as they are
4. **Execution**: Rendered config is passed to the step handler

### Template Syntax

LaunchBay uses **Pongo2** template engine (Django/Jinja2-style syntax):

**Basic variable access:**
```yaml
message: "Deploying to {{ target.env }}"          # Simple access
url: "https://{{ target.env }}.example.com"       # In strings
```

**In nested structures:**
```yaml
spec:
  environment: "{{ target.env }}"
  region: "{{ target.region }}"
  url: "https://{{ target.env }}-{{ target.region }}.example.com"
```

### Complete Variable Flow

**Phase 1: Deploy Creation**
```
HTTP Request → DeployService.Create() → DeployRepository.Create()
                                         ├─ targets: {env: "prod", region: "us"}
                                         └─ variables: {target: {env: "prod", region: "us"}, version: {...}, deploy: {...}, vars: {...}}
```

**Phase 2: Step Initialization**
```
InitializeDeployWorker → Parse step sequence → Create DeploySteps
                         (No rendering yet - configs stored as-is)
```

**Phase 3: Step Execution**
```
ExecuteStepWorker → StepExecutor.Execute()
                    ├─ Load step config: {message: "Deploy to {{ target.env }}"}
                    ├─ Load variables: {target: {env: "prod", region: "us"}, ...}
                    ├─ util.RenderTemplates()
                    │  └─ Render each string: {message: "Deploy to prod"}
                    └─ handler.Execute(renderedConfig)
```

### Practical Example

**Application Step Sequence:**
```yaml
type: StepSequence/v1
name: deploy-app
spec:
  deploy:
    hooks:
      pre:
        steps:
          - name: "log start"
            type: "stdlib.log"
            spec:
              message: "Starting deployment to {{ target.env }} in {{ target.region }}"
      execute:
        steps:
          - name: "run deploy"
            type: "stdlib.githubactions"
            spec:
              workflow: "deploy.yml"
              inputs:
                environment: "{{ target.env }}"
                region: "{{ target.region }}"
                url: "https://{{ target.env }}-{{ target.region }}.api.example.com"
      post:
        steps:
          - name: "log complete"
            type: "stdlib.log"
            spec:
              message: "Deployed to {{ target.env }}-{{ target.region }} successfully"
```

**Deploy Created With:**
- targets: `{env: "prod", region: "us-east"}`
- variables: `{target: {env: "prod", region: "us-east"}, version: {...}, deploy: {...}, vars: {...}}`

**Rendered Configs at Execution:**

Pre hook step:
```json
{
  "message": "Starting deployment to prod in us-east"
}
```

Execute hook step:
```json
{
  "workflow": "deploy.yml",
  "inputs": {
    "environment": "prod",
    "region": "us-east",
    "url": "https://prod-us-east.api.example.com"
  }
}
```

Post hook step:
```json
{
  "message": "Deployed to prod-us-east successfully"
}
```

### Important Notes

1. **Rendering is Per-Step**: Each step's config is rendered independently when that step executes
2. **No Dynamic Variables**: Variables are static - they're set when the deploy is created and don't change
3. **Undefined Variables Never Reach a Step**: A reference to a template variable nothing provides is refused when the step sequence is saved or the deploy is created (see docs/step-sequences.md); a template with a syntax error fails its step
4. **All String Values**: Only string values in configs are processed for templates; numbers, booleans, etc. are passed through as-is
5. **Available to All Step Types**: Both stdlib steps and external (satellite-based) steps receive rendered configs

### File References

- Variable creation: `internal/service/deploy.go` (`deployService.Create`), `internal/templatevar`
- Template rendering: `internal/execution/executor.go:178-208`
- Step execution: `internal/execution/executor.go:81`
- Execute step worker: `internal/queue/execute_step_worker.go`

## Error Handling

### Step Failure

When a step fails:

1. **ExecuteStepWorker** detects failure (`StepResult.Success=false`)
2. Marks step as failed in database
3. Calls `handleStepFailure()`
4. Checks for `onFailure` hook:
   - If `onFailure` hook exists and has steps:
     - Marks current hook as failed
     - Enqueues first step of `onFailure` hook
   - If no `onFailure` hook:
     - Marks entire deploy as failed
     - Job completes

### OnFailure Hook

The onFailure hook executes when any step in pre/execute/post fails:

```yaml
deploy:
  hooks:
    execute:
      steps:
        - type: stdlib.githubactions
          spec: {workflow: "deploy.yml"}
    onFailure:
      steps:
        - type: stdlib.log
          spec: {message: "Deployment failed, rolling back"}
        - type: stdlib.githubactions
          spec: {workflow: "rollback.yml"}
```

**Behavior:**
- Only runs if a step fails
- Skipped if all steps succeed
- Itself can fail (no recursive onFailure)
- After onFailure completes, deploy is marked as failed

### Job Retries

River automatically retries failed jobs:

**Retry Configuration (ExecuteStepWorker):**
- Max attempts: 4 (configured via `MaxAttempts()`)
- Fixed 10-second retry interval (configured via `NextRetry()`)
- Important for "no satellites available" errors where quick retry is desired

**Non-Retryable Errors:**
- Parse errors (invalid UUID)
- Schema validation failures
- Already completed steps (idempotency)
- Deploy already cancelled or failed

**Retryable Errors:**
- No satellites available (will retry up to max attempts)
- Network errors (connecting to satellites)
- Temporary database errors
- GitHub API rate limits

### Job Snoozing vs Retrying

**JobSnooze** (for waits):
- Intentional delay
- Doesn't count against retry attempts
- Used for: stdlib.wait, polling operations
- Same job rescheduled

**JobRetry** (for errors):
- Unintentional failure
- Counts against max attempts
- Uses exponential backoff
- New job attempt

## Satellite Integration

### Satellite-Based Steps

Some steps run on remote satellites rather than in the worker:

**Flow:**
1. Worker determines step is external type
2. Creates `SatelliteJob` record
3. Broadcasts job via NATS to all API instances
4. Satellite connected to any API instance receives job
5. Satellite executes step
6. Satellite reports results via WebSocket
7. API updates `SatelliteJob` record
8. Worker polls for completion, updates `DeployStep`

**Satellite Job States:**
- `pending` - Created, waiting for satellite
- `running` - Satellite is executing
- `completed` - Satellite completed successfully
- `failed` - Satellite reported failure
- `cancelled` - Job was cancelled (via hard cancel)
- `timeout` - No satellite response within deadline

**Communication:**
- NATS broadcast: Worker → All API instances
- WebSocket: Satellite ↔ Specific API instance
- Database polling: Worker checks SatelliteJob status

### Satellite Message Flow

```
Worker                    NATS                API Instances             Satellite
  |                        |                        |                     |
  |-- Broadcast job -----> |                        |                     |
  |                        |--- Publish ----------> |                     |
  |                        |                        |--- WebSocket -----> |
  |                        |                        |                     |
  |                        |                        | <-- Result -------- |
  |                        |                        |                     |
  | <-- Poll SatelliteJob -----|----------------------- |                     |
  |                        |                        |                     |
  |-- Update DeployStep ---|-----------------------                       |
```

## Key Architectural Decisions

### 1. Separate Initialize and Execute

**Why:**
- Separation of concerns
- Initialize can fail without affecting execution
- Can validate entire sequence before starting
- Easier to implement preflight checks

### 2. Sequential Step Execution

**Why:**
- Simpler to reason about
- Each step can depend on previous steps
- Easier failure handling
- Natural flow control

**Trade-off:** No parallel step execution (future enhancement)

### 3. Database as Source of Truth

**Why:**
- Survives worker restarts
- Multiple workers can process different deploys
- API can query real-time status
- Audit trail built-in

### 4. Job Snoozing for Waits

**Why:**
- No polling loops in worker
- Leverages River's scheduling
- Worker can process other jobs while waiting
- Natural retry mechanism for async operations

### 5. DeployCompletionService Interface

**Why:**
- Avoids circular dependency between service and queue packages
- Clean separation of concerns
- Easier to test
- Single source of truth for marking deploys complete

## File Reference

### Queue Package (`internal/queue/`)
- `initialize_deploy_worker.go` - Deployment initialization, cancellation handling
- `execute_step_worker.go` - Step execution, cancellation handling, satellite polling
- `deploy_worker.go` - Legacy worker (deprecated)
- `deploy_completion.go` - Completion service interface
- `river.go` - River queue setup, job cancellation (`CancelDeployJobs`)
- `nats.go` - NATS messaging setup
- `messages.go` - Message type definitions
- `test_helpers.go` - Shared test utilities

### Worker Entry Point
- `cmd/worker/main.go` - Worker process main function

### Service Layer
- `internal/service/deploy.go` - Deploy business logic including `Cancel()` method
- `internal/service/step_sequence_schema.go` - Schema validation

### Repository Layer
- `internal/repository/deploy.go` - Deploy data access (`SetCancelling`, `SetCancelled`)
- `internal/repository/deploystep.go` - Step data access (`MarkRemainingAsSkipped`)
- `internal/repository/satellite.go` - Satellite data access
- `internal/repository/satellitejob.go` - Satellite job data access (`GetRunningByDeployID`, `MarkAsCancelled`)
- `internal/repository/application_current_version.go` - Version tracking

### Execution Engine
- `internal/execution/step_executor.go` - Step execution logic
- `internal/execution/parser.go` - Step sequence parsing
- `internal/execution/types.go` - Execution type definitions

### Handler Layer
- `internal/handler/deploy.go` - HTTP request handling including `Cancel()` handler

### Satellite Messages
- `internal/satellitemsg/messages.go` - Satellite message types including `CancelJobMessage`

## Monitoring and Debugging

### Logging

Key log messages to watch:

**Initialize Worker:**
- "Initializing deploy" - Job started
- "Deploy already cancelled - skipping initialization" - Cancelled before init
- "Deploy is being cancelled - completing cancellation" - Soft cancel during init
- "Hook statuses initialized" - Hooks parsed
- "Deploy steps created" - Steps persisted
- "Enqueueing first step" - First execution job created
- "Deploy initialization complete" - Initialization done

**Execute Worker:**
- "Executing step" - Step execution started
- "Deploy already marked as failure - cancelling step execution" - Deploy failed
- "Deploy already cancelled - skipping step execution" - Deploy cancelled
- "Deploy is being cancelled - marking remaining steps as skipped" - Soft cancel
- "Step marked as running" - Step status updated
- "Step is waiting - using JobSnooze" - Wait operation
- "Satellite job dispatched - scheduling completion poll" - Satellite step dispatched
- "Polling for satellite job completion" - Checking satellite status
- "Satellite appears offline" - Satellite heartbeat timeout (>60 seconds)
- "Step execution complete" - Step finished
- "Hook completed" - All steps in hook done
- "Deploy marked as success" - Deployment complete
- "Deploy cancelled - stopping workflow" - Cancel detected between steps

**Cancellation:**
- "Soft cancel initiated for deploy" - Soft cancel started
- "Hard cancel completed for deploy" - Hard cancel finished
- "Cancelled River jobs for deploy" - River jobs cancelled
- "Sent cancel command to satellite" - Satellite notified
- "Marked remaining steps as skipped" - Steps skipped

**Errors:**
- "Failed to..." - Operation failures
- "Invalid step sequence definition" - Validation errors
- "No steps found for hook" - Configuration issues
- "No satellites available - will retry" - Satellite retry in progress
- "No satellites available after all retry attempts" - Satellite retry exhausted

### Database Queries for Debugging

**Check deploy status:**
```sql
SELECT public_id, status, current_hook, current_step_index, hook_statuses
FROM deploys
WHERE public_id = '<deploy-uuid>';
```

**Check step status:**
```sql
SELECT public_id, hook_name, step_index, status, step_type
FROM deploy_steps
WHERE deploy_id = (SELECT id FROM deploys WHERE public_id = '<deploy-uuid>')
ORDER BY hook_name, step_index;
```

**Check River jobs:**
```sql
SELECT id, state, kind, args, errors, attempt, scheduled_at
FROM river_job
WHERE args->>'deploy_id' = '<deploy-uuid>'
ORDER BY id DESC;
```

**Check current versions:**
```sql
SELECT acv.dimension_combination, v.version, d.status
FROM application_current_versions acv
JOIN versions v ON acv.current_version_id = v.id
JOIN deploys d ON acv.current_deploy_id = d.id
WHERE acv.application_id = (SELECT id FROM applications WHERE public_id = '<app-uuid>');
```

**Check cancelled/cancelling deploys:**
```sql
SELECT public_id, status, started, finished, current_hook, current_step_index
FROM deploys
WHERE status IN ('cancelling', 'cancelled')
ORDER BY started DESC
LIMIT 10;
```

**Check satellite jobs for a deploy:**
```sql
SELECT aj.public_id, aj.status, aj.job_type, a.name as satellite_name, aj.created_at
FROM satellite_jobs aj
JOIN satellites a ON aj.satellite_id = a.id
WHERE aj.deploy_id = (SELECT id FROM deploys WHERE public_id = '<deploy-uuid>')
ORDER BY aj.created_at DESC;
```

## Future Enhancements

Potential improvements to the worker architecture:

1. **Parallel Step Execution**: Allow steps within a hook to run concurrently
2. **Step Dependencies**: Explicit dependency graph between steps
3. **Conditional Execution**: Skip steps based on runtime conditions
4. **Manual Approval Steps**: Pause deployment for human approval
5. **Rollback Automation**: Automatic rollback on failure
6. **Deployment Windows**: Schedule deployments for specific times
7. **Multi-Region Deploys**: Coordinate deploys across regions
8. **Canary Deployments**: Gradual rollout with automatic monitoring
9. **Blue-Green Deployments**: Zero-downtime deployment strategy
10. **Deployment Metrics**: Track deployment duration, success rate, etc.

## Secrets

A step sequence references a secret as `{{ secrets.NAME }}`. Deploy creation
pins each name to the secret it will use and records a placeholder token; the
worker substitutes the token before rendering, so the template engine never
sees a secret reference. For a satellite step, the job carries the tokenised
config plus a map saying what each token stands for, and the satellite fetches the
values. For a stdlib step, which the worker runs itself, the worker resolves
the values immediately before the step and masks them in anything it logs.

The worker never holds a value for longer than one step, and never writes one
anywhere. See `docs/step-sequences.md` for the authoring rules and
`adr/secrets/satellite-side-resolution.md` for the boundary.
