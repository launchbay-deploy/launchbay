// Generated from openapi.json by scripts/generate-step-type-schema.js.
// Do not edit: run `npm run generate-client`.
//
// The step type editor validates against these. They come from the backend's
// own model so that a field added there reaches the editor without anyone
// editing a second copy. See TRO-33.

/** The whole entry spec, with every implementation's spec allowed. */
export const stepTypeEntrySpecSchema = {
  "additionalProperties": false,
  "properties": {
    "inputDefinition": {
      "description": "Array of input parameter definitions",
      "items": {
        "additionalProperties": false,
        "properties": {
          "defaultValue": {
            "description": "Default value (required if not required)"
          },
          "kind": {
            "description": "Set to \"secret\" when this input holds a credential. Such an input must reference a secret with {{ secrets.NAME }}; a literal value is refused when the step sequence is saved.",
            "enum": [
              "",
              "secret"
            ],
            "type": "string"
          },
          "name": {
            "description": "Input parameter name",
            "type": "string"
          },
          "renderable": {
            "default": false,
            "description": "Whether this input should be used to render the final step definition. Defaults to false.",
            "type": "boolean"
          },
          "required": {
            "description": "Whether this input is required",
            "type": "boolean"
          },
          "type": {
            "description": "Input type: string, bool, or number",
            "enum": [
              "string",
              "bool",
              "number"
            ],
            "type": "string"
          }
        },
        "required": [
          "name",
          "type",
          "required",
          "renderable"
        ],
        "type": "object"
      },
      "type": [
        "array",
        "null"
      ]
    },
    "spec": {
      "description": "Type-specific configuration (see oneOf schemas)",
      "oneOf": [
        {
          "additionalProperties": false,
          "properties": {
            "dockerCommand": {
              "description": "Docker command to execute (optional)",
              "items": {
                "type": "string"
              },
              "type": [
                "array",
                "null"
              ]
            },
            "dockerEntrypoint": {
              "description": "Custom docker entrypoint (optional)",
              "items": {
                "type": "string"
              },
              "type": [
                "array",
                "null"
              ]
            },
            "dockerImage": {
              "description": "Docker image to execute",
              "minLength": 1,
              "type": "string"
            },
            "timeout": {
              "description": "How long a step of this type may run, in seconds. If omitted, the satellite's default of 5 minutes applies.",
              "format": "int64",
              "minimum": 0,
              "type": "integer"
            },
            "type": {
              "default": "RunDockerContainerV1",
              "description": "Discriminator field",
              "enum": [
                "RunDockerContainerV1"
              ],
              "type": "string"
            }
          },
          "required": [
            "type",
            "dockerImage"
          ],
          "type": "object"
        },
        {
          "additionalProperties": false,
          "properties": {
            "type": {
              "default": "RunArgoWorkflowV1",
              "description": "Discriminator field",
              "enum": [
                "RunArgoWorkflowV1"
              ],
              "type": "string"
            },
            "workflowMetadata": {
              "description": "Argo workflow metadata"
            },
            "workflowSpec": {
              "description": "Argo workflow spec"
            }
          },
          "required": [
            "type",
            "workflowSpec",
            "workflowMetadata"
          ],
          "type": "object"
        },
        {
          "additionalProperties": false,
          "properties": {
            "podMetadata": {
              "description": "Kubernetes pod metadata"
            },
            "podSpec": {
              "description": "Kubernetes pod spec"
            },
            "skipPodDeletion": {
              "default": "Never",
              "description": "When to skip pod deletion after completion. Never (default): always delete. Always: never delete. OnFailure: keep pod only when it fails.",
              "enum": [
                "Never",
                "Always",
                "OnFailure"
              ],
              "type": "string"
            },
            "timeout": {
              "description": "How long a step of this type may run, in seconds. If omitted, the satellite's default of 5 minutes applies.",
              "format": "int64",
              "minimum": 0,
              "type": "integer"
            },
            "type": {
              "default": "RunKubernetesPodV1",
              "description": "Discriminator field",
              "enum": [
                "RunKubernetesPodV1"
              ],
              "type": "string"
            }
          },
          "required": [
            "type",
            "podSpec",
            "podMetadata"
          ],
          "type": "object"
        }
      ]
    }
  },
  "required": [
    "inputDefinition",
    "spec"
  ],
  "type": "object"
} as const;

/** The step type implementations the backend publishes. */
export type StepTypeImplementation = 'RunDockerContainerV1' | 'RunArgoWorkflowV1' | 'RunKubernetesPodV1';

/** One spec schema per implementation, for narrowing the editor. */
export const stepTypeSpecSchemas: Record<StepTypeImplementation, unknown> = {
  "RunDockerContainerV1": {
    "additionalProperties": false,
    "properties": {
      "dockerCommand": {
        "description": "Docker command to execute (optional)",
        "items": {
          "type": "string"
        },
        "type": [
          "array",
          "null"
        ]
      },
      "dockerEntrypoint": {
        "description": "Custom docker entrypoint (optional)",
        "items": {
          "type": "string"
        },
        "type": [
          "array",
          "null"
        ]
      },
      "dockerImage": {
        "description": "Docker image to execute",
        "minLength": 1,
        "type": "string"
      },
      "timeout": {
        "description": "How long a step of this type may run, in seconds. If omitted, the satellite's default of 5 minutes applies.",
        "format": "int64",
        "minimum": 0,
        "type": "integer"
      },
      "type": {
        "default": "RunDockerContainerV1",
        "description": "Discriminator field",
        "enum": [
          "RunDockerContainerV1"
        ],
        "type": "string"
      }
    },
    "required": [
      "type",
      "dockerImage"
    ],
    "type": "object"
  },
  "RunArgoWorkflowV1": {
    "additionalProperties": false,
    "properties": {
      "type": {
        "default": "RunArgoWorkflowV1",
        "description": "Discriminator field",
        "enum": [
          "RunArgoWorkflowV1"
        ],
        "type": "string"
      },
      "workflowMetadata": {
        "description": "Argo workflow metadata"
      },
      "workflowSpec": {
        "description": "Argo workflow spec"
      }
    },
    "required": [
      "type",
      "workflowSpec",
      "workflowMetadata"
    ],
    "type": "object"
  },
  "RunKubernetesPodV1": {
    "additionalProperties": false,
    "properties": {
      "podMetadata": {
        "description": "Kubernetes pod metadata"
      },
      "podSpec": {
        "description": "Kubernetes pod spec"
      },
      "skipPodDeletion": {
        "default": "Never",
        "description": "When to skip pod deletion after completion. Never (default): always delete. Always: never delete. OnFailure: keep pod only when it fails.",
        "enum": [
          "Never",
          "Always",
          "OnFailure"
        ],
        "type": "string"
      },
      "timeout": {
        "description": "How long a step of this type may run, in seconds. If omitted, the satellite's default of 5 minutes applies.",
        "format": "int64",
        "minimum": 0,
        "type": "integer"
      },
      "type": {
        "default": "RunKubernetesPodV1",
        "description": "Discriminator field",
        "enum": [
          "RunKubernetesPodV1"
        ],
        "type": "string"
      }
    },
    "required": [
      "type",
      "podSpec",
      "podMetadata"
    ],
    "type": "object"
  }
};
