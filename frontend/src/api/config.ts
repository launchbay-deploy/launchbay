import { Configuration } from '../generated/src/runtime';
import { OrganizationsApi } from '../generated/src/apis/OrganizationsApi';
import { ApplicationGroupsApi } from '../generated/src/apis/ApplicationGroupsApi';
import { ApplicationsApi } from '../generated/src/apis/ApplicationsApi';
import { DimensionGroupsApi } from '../generated/src/apis/DimensionGroupsApi';
import { VersionsApi } from '../generated/src/apis/VersionsApi';
import { DeploysApi } from '../generated/src/apis/DeploysApi';
import { RolloutsApi } from '../generated/src/apis/RolloutsApi';
import { DeployFreezesApi } from '../generated/src/apis/DeployFreezesApi';
import { UsersApi } from '../generated/src/apis/UsersApi';
import { GitHubApi } from '../generated/src/apis/GitHubApi';
import { ConnectionsApi } from '../generated/src/apis/ConnectionsApi';
import { SchemaApi } from '../generated/src/apis/SchemaApi';
import { AuthenticationApi } from '../generated/src/apis/AuthenticationApi';
import { SatellitesApi } from '../generated/src/apis/SatellitesApi';
import { StepTypeRegistryApi } from '../generated/src/apis/StepTypeRegistryApi';
import { APIKeysApi } from '../generated/src/apis/APIKeysApi';
import { SecretsApi } from '../generated/src/apis/SecretsApi';
import { ConnectedAppsApi } from '../generated/src/apis/ConnectedAppsApi';
import { InstallationApi } from '../generated/src/apis/InstallationApi';

// Read backend URL: Vite env vars first, then window.ENV (if not placeholder)
const viteBackendUrl = import.meta.env.VITE_BACKEND_URL;
const windowBackendUrl = window.ENV?.BACKEND_URL;
if (!viteBackendUrl && (!windowBackendUrl || windowBackendUrl.startsWith('__'))) {
  throw new Error('Missing required config: BACKEND_URL. Set VITE_BACKEND_URL in .env or BACKEND_URL in config.js');
}
const BACKEND_URL = viteBackendUrl || windowBackendUrl;

/** Where the API lives, which is not necessarily where this page came from. */
export const backendUrl: string = BACKEND_URL;

/**
 * This bundle's own version, fixed when it was built. It can differ from the
 * backend's, in a tab left open across an upgrade or when the operator
 * overrides the backend's version.
 */
export const frontendVersion: string = import.meta.env.VITE_APP_VERSION || 'dev';

// Where API calls get their access token: the signed-in session registers
// itself here (see auth/session.ts). Asked on every request, so an expired token is refreshed
// rather than sent.
let tokenProvider: (() => Promise<string>) | undefined;

export function setTokenProvider(provider: (() => Promise<string>) | undefined) {
  tokenProvider = provider;
}

/** A currently-valid access token, or undefined when nobody is signed in. */
export async function getAccessToken(): Promise<string | undefined> {
  if (!tokenProvider) return undefined;
  try {
    return await tokenProvider();
  } catch {
    return undefined;
  }
}

const config = new Configuration({
  basePath: `${BACKEND_URL}`,
  accessToken: async () => (await getAccessToken()) ?? '',
  middleware: [
    {
      pre: async (context) => {
        // Always add Authorization header if we have a token, even if OpenAPI spec doesn't specify security
        const token = await getAccessToken();
        if (!token) return context;
        const headers = (context.init.headers ?? {}) as Record<string, string>;
        if (!headers['Authorization']) {
          headers['Authorization'] = `Bearer ${token}`;
        }
        context.init.headers = headers;
        return context;
      },
    },
  ],
});

// Sign-in and token refresh go through a client that never sends a token:
// refreshing must not wait on the token it is refreshing.
export const publicAuthenticationApi = new AuthenticationApi(new Configuration({ basePath: `${BACKEND_URL}` }));

export const organizationsApi = new OrganizationsApi(config);
export const applicationGroupsApi = new ApplicationGroupsApi(config);
export const applicationsApi = new ApplicationsApi(config);
export const dimensionGroupsApi = new DimensionGroupsApi(config);
export const versionsApi = new VersionsApi(config);
export const deploysApi = new DeploysApi(config);
export const rolloutsApi = new RolloutsApi(config);
export const deployFreezesApi = new DeployFreezesApi(config);
export const usersApi = new UsersApi(config);
export const githubApi = new GitHubApi(config);
export const connectionsApi = new ConnectionsApi(config);
export const schemaApi = new SchemaApi(config);
export const authenticationApi = new AuthenticationApi(config);
export const satellitesApi = new SatellitesApi(config);
export const stepTypeRegistryApi = new StepTypeRegistryApi(config);
export const apiKeysApi = new APIKeysApi(config);
export const secretsApi = new SecretsApi(config);
export const connectedAppsApi = new ConnectedAppsApi(config);
export const installationApi = new InstallationApi(config);
