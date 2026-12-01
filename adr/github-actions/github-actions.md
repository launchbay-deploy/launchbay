# Github actions

In addition to the "log" and "wait" step types, we will add a "stdlib.githubactions" step type.

This will be used to invoke github actions.

It will be invoked by the worker, and after invocation WOrkers should use the River "snooze" functionality to 
wake up periodically and check for completion or failure of the action

## Inputs
this step type takes the following inputs:
owner: user/org owning the repo
repo: repo name
connection_name: name of the connection to use to invoke the action. We should verify that the specified connection is of type github, and that it is valid
action_path: path to the action in the repo
action_input: dict/object containing input to the action

Everything is required except action_input, which is optional and defaults to an empty object ({})

## Implementation
The Connection in question contains the org's installation id. Furthermore, 
we also need the private key for the github app in order to make requests to invoke the action. This will be supplied as
a text file that can be read by the worker.
The worker will use the installation id and private key to authenticate with the github api and invoke the action.
