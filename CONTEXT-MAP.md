# Context Map

## Contexts

- [Backend](./backend/CONTEXT.md): the API, worker and satellite; owns the deployment domain model
- [Frontend](./frontend/CONTEXT.md): the admin UI; uses the backend's vocabulary and adds only UI-specific terms

## Relationships

- **Frontend → Backend**: the frontend consumes the backend's OpenAPI document; its generated client is the only channel. Terms flow from backend to frontend, never the other way.
