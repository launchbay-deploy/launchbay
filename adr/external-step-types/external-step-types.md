# External Step Types

for step types registered in the db (so-called external step types) we will use the org's active satellite(s) to execute the docker container. Here's the logic:
1. The worker determines that the step type is external. It will create a docker container instruction for the step based on the step type and the steps parameters (spec).

For instance, this registered step type:
```
step type name: "stuff"
version: 1
docker_image: ubuntu
entrypoint: ["/bin/bash", "c"]
command: ["echo $STUFF"]
input_definition: [{"name": "stuff", "type": "string", "required": true}]
```

and this step:
```
{
              "name": "Wait",
              "type": "stuff",
              "spec": {
                "stuff": "ruff"
              }
            }
```

should result in this docker statement:
`docker run -e STUFF=ruff ubuntu /bin/bash -c 'echo $STUFF'`

That is, all inputs should be passed as environment variables (upper-cased) to the docker container.

2. The worker will use broadcast to send the docker container instruction to the org's active satellites fitting for the current dimensions
3. The satellite will execute the docker container instruction and record the output. The output will be passed back to the worker for recording in the database.

The worker should not block while waiting for the satellite to execute the docker container. 
We can use the fact that the satellite will communicate the result to the api over websocket, and this will act as the mechanism to inform the worker that the satellite is done.