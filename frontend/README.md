# LaunchBay Admin Frontend

A minimalist admin interface for the LaunchBay API built with React, Tailwind CSS, and Vite.

## Features

- **Organizations**: Create, view, edit, and delete organizations
- **Application Groups**: Manage application groups within organizations
- **Applications**: Create applications and manage their deploy steps
- **Deploy Steps**: Define reusable deployment steps with OCI containers
- **Dimension Groups**: Configure dimension groups with validation rules
- **Users**: Manage users within organizations

## Getting Started

### Prerequisites

- Node.js 18+ and npm
- LaunchBay API running at http://localhost:8080

### Installation

```bash
npm install
```

### Development

```bash
npm run dev
```

The application will start at http://localhost:5173

Point it at the API with `VITE_BACKEND_URL` (or `BACKEND_URL` in the container). Sign-in needs no frontend configuration: the frontend asks the API how people sign in. See [docs/sign-in.md](../docs/sign-in.md).

The consent screen MCP clients send people to (`/oauth/consent`) is served by the frontend too, and needs no configuration either. See [docs/mcp.md](../docs/mcp.md).

### Build

```bash
npm run build
```

### Preview Production Build

```bash
npm run preview
```

## Project Structure

```
src/
├── api/
│   └── client.js          # API client with all endpoint methods
├── components/
│   └── Layout.jsx         # Main layout with navigation
├── pages/
│   ├── Organizations.jsx
│   ├── OrganizationDetail.jsx
│   ├── ApplicationGroups.jsx
│   ├── Applications.jsx
│   ├── DeploySteps.jsx
│   ├── DimensionGroups.jsx
│   └── Users.jsx
├── App.jsx                # Router configuration
├── main.jsx              # Application entry point
└── index.css             # Tailwind CSS imports
```

## API Configuration

The API base URL is configured in `src/api/client.js`. By default, it points to `http://localhost:8080`.

To change the API URL, modify the `API_BASE_URL` constant in `src/api/client.js`.
