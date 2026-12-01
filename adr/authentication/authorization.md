# Authorization

Both users and org-api-keys need to be authorized. We should research the following:
- implement an internal authorization scheme
- use an opensearch project service such as OpenFGA to manage authorization

In any case, the requirements are:

- Ability to define _what_ a user can do at a certain _level_

_level_ can be:
- organization
- application group
- application

_what_ can be:
- deploy app
- create a version
- create app
- create application group

we'll add more in the future

