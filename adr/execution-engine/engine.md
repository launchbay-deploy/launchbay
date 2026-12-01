# Execution Engine

The core of launchbay is the ability to execute a number of steps (a step sequence) reliably. 
This is done by inspecting the step sequence definition for an application, parsing each step and executing it in order.

By default, when an application is deployed, we assume the "deploy" method is meant. However, there is also an "undeploy" method.
Each method has a number of hooks:
- Pre: Run before the main event (deploy/undeploy) starts
- Execute: Run the main event if "Pre" was successful
- Post: Run after the main event if the main event succeeded
- OnFailure: Run after the main event if the main event failed

## Implementation
When a deploy is created, we know the application (which contains the step sequence definition), the version to deploy, 
and we know the dimension groups to deploy to. We also know if its a "deploy" or "undeploy".

We should do the following when a deploy is created:
- Create a deploy entry in the database, set status to "pending"
- Copy the relevant step sequence definition and store it in deploy entry the database
- Investigate which hooks are defined for the deploy. For example, if "Pre" is defined, we should set "Pre" status to "pending". 
If Pre is not defined, we can set it to "success". Similar logic can be used for the other hooks.

For the hooks that are defined, we should parse the steps and execute them in order. This is coordinated by the Worker.
Some steps may be handed of to the Satellite, but for now let's assume everything is run on the Worker.

As the worker moves thru the hooks and steps, it should also store logged output in the database, and keep track of the status of each step.
Everything should be done using River queues, so that a random worker can pick up the next step.

When the worker is starting to perfor the first step in the first defined hook, it should set the overall status of the deploy to "running".
When the worker is done with the last step in the last defined hook, it should set the overall status of the deploy to "success".
If any step fails, it should set the overall status of the deploy to "failure".


## Definitions
For the hooks that _are_ defined, which need to parse the defined steps. Launchbay will have two types of steps:
- Standard library steps: These are build-in to Launchbay
- Custom steps: These are defined by the user, and only the schema for the step is known by Launchbay - 
the actual implementation is not interesting since Launchbay will make an external call to invoke it.




However, for the standard library steps, we need to define a few starting types. Lets keep it simple and implement two:

### stdlib.wait
This step will wait for a given amount of time, using River's "scheduled jobs" feature.
It will have a single input: 'waitTimeSecs'

### stdlib.log
This step will log a message to the console. It will have a single input: 'message'