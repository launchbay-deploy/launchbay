# Execution Engine Implementation Plan

## Overview

This document outlines the implementation plan for the Launchbay execution engine, which reliably executes step sequences for application deployments using a hook-based architecture and River queue orchestration.

## Core Concepts

### Hooks & Execution Flow
```
Deploy Created → Pre Hook → Execute Hook → Post Hook (success) / OnFailure Hook (failure) → Complete
```

Each hook contains zero or more steps that execute sequentially. The engine uses River jobs to ensure reliability and allow any worker to process the next step.

### Status Transitions
```
Deploy: pending → running → success/failure
Hooks:  pending → running → success/failure/skipped
Steps:  pending → running → success/failure
```

---

## Phase 1: Database Schema Extensions

### 1.1 Extend Deploy Entity

Add fields to track execution state:

```go
// In ent/schema/deploy.go
field.Text("step_sequence_definition").
    Optional().
    Comment("JSON copy of the step sequence at deploy time")

field.JSON("hook_statuses", map[string]string{}).
    Optional().
    Comment("Status of each hook: {pre: pending, execute: running, post: success, onFailure: skipped}")

field.Text("current_hook").
    Optional().
    Comment("Currently executing hook name")

field.Int("current_step_index").
    Default(0).
    Comment("Index of currently executing step within hook")
```

### 1.2 Create DeployStep Entity

New entity to track individual step execution:

```go
// ent/schema/deploy_step.go
type DeployStep struct {
    ent.Schema
}

func (DeployStep) Fields() []ent.Field {
    return []ent.Field{
        field.UUID("public_id", uuid.UUID{}).
            Default(uuid.New).
            Unique().
            Immutable(),
        field.String("hook_name").
            Comment("Hook this step belongs to: pre, execute, post, onFailure"),
        field.Int("step_index").
            Comment("Order within hook"),
        field.String("step_type").
            Comment("Type: stdlib.wait, stdlib.log, custom.foo"),
        field.JSON("step_config", map[string]interface{}{}).
            Comment("Step configuration/parameters"),
        field.Enum("status").
            Values("pending", "running", "success", "failure").
            Default("pending"),
        field.Text("output").
            Optional().
            Comment("Logged output from step execution"),
        field.Time("started_at").
            Optional(),
        field.Time("completed_at").
            Optional(),
        field.String("error_message").
            Optional(),
    }
}

func (DeployStep) Edges() []ent.Edge {
    return []ent.Edge{
        edge.From("deploy", Deploy.Type).
            Ref("steps").
            Unique().
            Required(),
    }
}
```

### 1.3 Add Edge to Deploy

```go
// In ent/schema/deploy.go
edge.To("steps", DeployStep.Type)
```

---

## Phase 2: Step Sequence Definition & Parsing

### 2.1 Define Step Sequence Schema

```go
// internal/execution/schema.go
type StepSequence struct {
    Deploy   *HookDefinition `json:"deploy,omitempty"`
    Undeploy *HookDefinition `json:"undeploy,omitempty"`
}

type HookDefinition struct {
    Pre       []Step `json:"pre,omitempty"`
    Execute   []Step `json:"execute,omitempty"`
    Post      []Step `json:"post,omitempty"`
    OnFailure []Step `json:"onFailure,omitempty"`
}

type Step struct {
    Type   string                 `json:"type"`   // e.g., "stdlib.wait", "custom.foo"
    Config map[string]interface{} `json:"config"` // Step-specific parameters
}
```

### 2.2 Parser Implementation

```go
// internal/execution/parser.go
type Parser struct{}

// ParseStepSequence validates and parses step sequence JSON
func (p *Parser) ParseStepSequence(raw string) (*StepSequence, error)

// GetHooksForMethod returns the hooks for deploy/undeploy
func (p *Parser) GetHooksForMethod(seq *StepSequence, method string) (*HookDefinition, error)

// ValidateStep checks if step type is known and config is valid
func (p *Parser) ValidateStep(step Step) error
```

### 2.3 Application Integration

Store step sequence definition in Application entity (if not already present):

```go
// In ent/schema/application.go
field.Text("step_sequence_definition").
    Optional().
    Comment("JSON definition of deployment hooks and steps")
```

---

## Phase 3: River Job Types

### 3.1 InitializeDeployJob

**Purpose**: Parse step sequence, create deploy steps in DB, enqueue first step

```go
// internal/queue/initialize_deploy_worker.go
type InitializeDeployJobArgs struct {
    DeployID string `json:"deploy_id"`
}

func (InitializeDeployJobArgs) Kind() string { return "initialize_deploy" }

type InitializeDeployWorker struct {
    river.WorkerDefaults[InitializeDeployJobArgs]
    // repos...
}

func (w *InitializeDeployWorker) Work(ctx context.Context, job *river.Job[InitializeDeployJobArgs]) error {
    // 1. Load deploy, application, step sequence
    // 2. Parse hooks for deploy method
    // 3. Determine which hooks are defined
    // 4. Initialize hook_statuses map
    // 5. Create DeployStep records for all steps in all hooks
    // 6. Set deploy status to "pending"
    // 7. Enqueue ExecuteStepJob for first step in first hook
    return nil
}
```

### 3.2 ExecuteStepJob

**Purpose**: Execute a single step, enqueue next step or complete hook

```go
// internal/queue/execute_step_worker.go
type ExecuteStepJobArgs struct {
    DeployID  string `json:"deploy_id"`
    StepID    string `json:"step_id"`
    HookName  string `json:"hook_name"`
    StepIndex int    `json:"step_index"`
}

func (ExecuteStepJobArgs) Kind() string { return "execute_step" }

type ExecuteStepWorker struct {
    river.WorkerDefaults[ExecuteStepJobArgs]
    stepExecutor *StepExecutor
    // repos...
}

func (w *ExecuteStepWorker) Work(ctx context.Context, job *river.Job[ExecuteStepJobArgs]) error {
    // 1. Load deploy and step
    // 2. Update deploy status to "running" (if first step)
    // 3. Update hook status to "running" (if first step in hook)
    // 4. Update step status to "running"
    // 5. Execute step via StepExecutor
    // 6. Save step output and status
    // 7. If step failed:
    //    - Update hook status to "failure"
    //    - Check if OnFailure hook exists, enqueue if yes
    //    - Otherwise, set deploy status to "failure"
    // 8. If step succeeded:
    //    - Check if more steps in current hook, enqueue next step
    //    - If hook complete, update hook status to "success"
    //    - Check if more hooks to run, enqueue first step of next hook
    //    - If all hooks complete, set deploy status to "success"
    return nil
}
```

---

## Phase 4: Step Executor

### 4.1 Executor Interface

```go
// internal/execution/executor.go
type StepExecutor struct {
    handlers map[string]StepHandler
}

type StepHandler interface {
    Execute(ctx context.Context, config map[string]interface{}) (*StepResult, error)
}

type StepResult struct {
    Success bool
    Output  string
    Error   error
}

func NewStepExecutor() *StepExecutor {
    e := &StepExecutor{handlers: make(map[string]StepHandler)}

    // Register standard library handlers
    e.Register("stdlib.wait", &WaitStepHandler{})
    e.Register("stdlib.log", &LogStepHandler{})

    return e
}

func (e *StepExecutor) Execute(ctx context.Context, stepType string, config map[string]interface{}) (*StepResult, error) {
    handler, ok := e.handlers[stepType]
    if !ok {
        return nil, fmt.Errorf("unknown step type: %s", stepType)
    }
    return handler.Execute(ctx, config)
}
```

### 4.2 Standard Library: stdlib.wait

```go
// internal/execution/stdlib/wait.go
type WaitStepHandler struct {
    riverClient *river.Client[pgx.Tx]
}

func (h *WaitStepHandler) Execute(ctx context.Context, config map[string]interface{}) (*StepResult, error) {
    waitTimeSecs, ok := config["waitTimeSecs"].(float64)
    if !ok {
        return &StepResult{Success: false, Error: errors.New("waitTimeSecs not specified")}, nil
    }

    // Schedule a continuation job to run after wait time
    // This allows the worker to process other jobs during the wait
    scheduledAt := time.Now().Add(time.Duration(waitTimeSecs) * time.Second)

    // Note: This requires a WaitCompleteJob to be enqueued with ScheduledAt
    // The ExecuteStepWorker should detect stdlib.wait and handle scheduling

    return &StepResult{
        Success: true,
        Output:  fmt.Sprintf("Waiting for %d seconds", int(waitTimeSecs)),
    }, nil
}
```

### 4.3 Standard Library: stdlib.log

```go
// internal/execution/stdlib/log.go
type LogStepHandler struct{}

func (h *LogStepHandler) Execute(ctx context.Context, config map[string]interface{}) (*StepResult, error) {
    message, ok := config["message"].(string)
    if !ok {
        return &StepResult{Success: false, Error: errors.New("message not specified")}, nil
    }

    // Log the message
    slog.Info("Deploy step log", "message", message)

    return &StepResult{
        Success: true,
        Output:  message,
    }, nil
}
```

---

## Phase 5: Service Layer Integration

### 5.1 Update DeployService.Create

```go
// internal/service/deploy.go
func (s *DeployService) Create(ctx context.Context, req CreateDeployRequestModel, ...) (*DeployDetailResponseModel, error) {
    // ... existing code to create deploy record ...

    // Copy step sequence definition from application to deploy
    app, _ := s.appRepo.GetByPublicID(...)
    deploy.StepSequenceDefinition = app.StepSequenceDefinition

    // Initialize hook statuses (all pending initially)
    deploy.HookStatuses = map[string]string{
        "pre": "pending",
        "execute": "pending",
        "post": "pending",
        "onFailure": "skipped",
    }

    // Save deploy
    dep, err := s.repo.Create(...)

    // Enqueue InitializeDeployJob instead of direct DeployJob
    if err := queue.InsertInitializeDeployJob(ctx, org.PublicID.String(), dep.PublicID.String()); err != nil {
        logger.Error("Failed to insert initialize deploy job", "error", err)
    }

    return &response, nil
}
```

---

## Phase 6: API Endpoints for Observability

### 6.1 Get Deploy Steps

```go
// GET /api/v1/organizations/{organization-id}/deploys/{deploy-id}/steps
type DeployStepResponseModel struct {
    ID          string                 `json:"id"`
    HookName    string                 `json:"hookName"`
    StepIndex   int                    `json:"stepIndex"`
    StepType    string                 `json:"stepType"`
    StepConfig  map[string]interface{} `json:"stepConfig"`
    Status      string                 `json:"status"`
    Output      string                 `json:"output,omitempty"`
    StartedAt   *time.Time             `json:"startedAt,omitempty"`
    CompletedAt *time.Time             `json:"completedAt,omitempty"`
    ErrorMessage string                `json:"errorMessage,omitempty"`
}
```

### 6.2 Get Deploy with Hook Status

Extend existing deploy detail response to include:
```go
type DeployDetailResponseModel struct {
    // ... existing fields ...
    HookStatuses map[string]string `json:"hookStatuses"`
    CurrentHook  string            `json:"currentHook,omitempty"`
    CurrentStep  int               `json:"currentStep"`
    TotalSteps   int               `json:"totalSteps"`
}
```

---

## Implementation Phases Summary

### Phase 1: Database (2-3 hours)
- [ ] Add fields to Deploy entity
- [ ] Create DeployStep entity
- [ ] Run Ent code generation
- [ ] Create database migrations

### Phase 2: Parsing (2-3 hours)
- [ ] Define step sequence schema types
- [ ] Implement parser with validation
- [ ] Write parser tests
- [ ] Add step_sequence_definition to Application

### Phase 3: River Jobs (4-5 hours)
- [ ] Implement InitializeDeployJob
- [ ] Implement ExecuteStepJob
- [ ] Register workers with River client
- [ ] Handle job failures and retries

### Phase 4: Step Execution (3-4 hours)
- [ ] Create StepExecutor framework
- [ ] Implement stdlib.wait handler
- [ ] Implement stdlib.log handler
- [ ] Handle scheduled jobs for wait steps
- [ ] Write execution tests

### Phase 5: Integration (2-3 hours)
- [ ] Update DeployService.Create
- [ ] Update deploy status tracking
- [ ] Add hook status initialization
- [ ] Test end-to-end flow

### Phase 6: Observability (2-3 hours)
- [ ] Create deploy steps endpoint
- [ ] Extend deploy detail response
- [ ] Add step logs retrieval
- [ ] Frontend integration points

**Total Estimated Time: 15-21 hours**

---

## Example Step Sequence Definition

```json
{
  "deploy": {
    "pre": [
      {
        "type": "stdlib.log",
        "config": {
          "message": "Starting deployment"
        }
      },
      {
        "type": "stdlib.wait",
        "config": {
          "waitTimeSecs": 5
        }
      }
    ],
    "execute": [
      {
        "type": "stdlib.log",
        "config": {
          "message": "Deploying application"
        }
      }
    ],
    "post": [
      {
        "type": "stdlib.log",
        "config": {
          "message": "Deployment complete"
        }
      }
    ],
    "onFailure": [
      {
        "type": "stdlib.log",
        "config": {
          "message": "Deployment failed - rolling back"
        }
      }
    ]
  }
}
```

---

## Testing Strategy

### Unit Tests
- Parser validation logic
- Step executor handlers
- Hook status transitions
- Job argument serialization

### Integration Tests
- Full deploy flow from creation to completion
- Hook execution order
- Failure handling and OnFailure hook
- Scheduled step execution
- Multiple concurrent deploys

### E2E Tests
- API → Job → Execution → Status Updates
- Step logs visible via API
- Deploy cancellation (future)

---

## Future Enhancements

1. **Step Cancellation**: Cancel in-progress deploys
2. **Step Retry Logic**: Retry individual failed steps
3. **Parallel Steps**: Execute independent steps concurrently
4. **Custom Step Registry**: Allow users to register custom step types
5. **Satellite Execution**: Delegate certain steps to satellites
6. **Rollback Automation**: Automatic undeploy on failure
7. **Conditional Steps**: Skip steps based on conditions
8. **Step Dependencies**: DAG-based execution order
