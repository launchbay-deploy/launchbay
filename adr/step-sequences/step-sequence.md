The application currently has db schema for "deploy step" and "job definition". Get rid of those, and related api endpoints, tests etc.

Then, implement a new type "step sequence definition" on the application which holds a json structure. An example of that you can see in the "deploy-execute.yml" file in this folder.
The type system, such as "ExecuteGithubActionsV1" will be extendable.

- Implement these changes in the db, and add support for making changes to the step sequence definition
- Add an endpoint that can supply the openapi schema for the json, to aid when using an editor with openapi support
