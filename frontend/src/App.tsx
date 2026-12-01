import { Routes, Route, Navigate, Outlet, useLocation } from 'react-router-dom';
import { useAuth } from './auth/AuthContext';
import Login from './pages/Login';
import OidcSignIn from './pages/OidcSignIn';
import ConnectedAppConsent, { ConsentLinkError } from './pages/ConnectedAppConsent';
import { decideConsentRoute } from './oauth/consentRoute';
import { useEffect, useState } from 'react';
import Layout from './components/Layout';
import { OrganizationProvider } from './org/OrganizationContext';
import { MyOrganizationProvider, type MyOrganization } from './org/MyOrganizationContext';
import { ApplicationGroupsProvider } from './contexts/ApplicationGroupsContext';
import { ThemeProvider } from './theme/ThemeProvider';
import { LegacyOrgRedirect } from './org/LegacyOrgRedirect';
import OrganizationDetail from './pages/OrganizationDetail';
import ApplicationGroups from './pages/ApplicationGroups';
import Applications from './pages/Applications';
import ApplicationLayout from './app/ApplicationLayout';
import ApplicationOverview from './pages/ApplicationOverview';
import ApplicationSettings from './pages/ApplicationSettings';
import StepSequenceEditorPage from './pages/StepSequenceEditorPage';
import TargetVariables from './pages/TargetVariables';
import OpenValues from './pages/OpenValues';
import EffectiveSecrets from './pages/EffectiveSecrets';
import StepTypeRegistries from './pages/StepTypeRegistries';
import StepTypeRegistryEditorPage from './pages/StepTypeRegistryEditorPage';
import Versions from './pages/Versions';
import Secrets from './pages/Secrets';
import Deploys from './pages/Deploys';
import DeployDetail from './pages/DeployDetail';
import DimensionGroups from './pages/DimensionGroups';
import Users from './pages/Users';
import Satellites from './pages/Satellites';
import SatelliteJobs from './pages/SatelliteJobs';
import GitHubCallback from './pages/GitHubCallback';
import APIKeys from './pages/APIKeys';
import SecretBackends from './pages/SecretBackends';
import UserSettings from './pages/UserSettings';
import { authenticationApi, organizationsApi } from './api/config';
import { UserSettingsProvider, parseDefaultLocation, useUserSettings } from './contexts/UserSettingsContext';
import type { UserSettingsResponseModel, DefaultLocationMetaResponse } from './generated/src/models';

function resolveDefaultLocationUrl(orgSlug: string, defaultLocation: string | null, meta?: DefaultLocationMetaResponse): string | null {
  const parsed = parseDefaultLocation(defaultLocation);
  if (!parsed) return null;

  if (parsed.type === 'app-group') {
    return `/orgs/${orgSlug}/application-groups/${parsed.id}/applications`;
  }

  // For app:<id>, we need the app group ID from the meta
  const appGroupId = meta?.application_group_id;
  if (!appGroupId) return null;

  return `/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${parsed.id}`;
}

function RootRedirect({ orgSlug }: { orgSlug: string }) {
  const { settings } = useUserSettings();

  if (!orgSlug) {
    return <div className="flex items-center justify-center h-screen">Loading...</div>;
  }

  const url = resolveDefaultLocationUrl(orgSlug, settings.default_location, settings.default_location_meta);

  // The organizations list is gone, so the fallback is the organization's own
  // content. Which page that should be is deliberately still open.
  return <Navigate to={url || `/orgs/${orgSlug}/application-groups`} replace />;
}

function RedirectToIdentityProvider({ loginWithRedirect }: { loginWithRedirect?: () => void }) {
  // In an effect, not during render: StrictMode renders twice.
  useEffect(() => {
    loginWithRedirect?.();
  }, [loginWithRedirect]);
  return <div className="flex items-center justify-center h-screen">Redirecting to sign in...</div>;
}

function App() {
  const { signInMethod, isAuthenticated, isLoading, loginWithRedirect, signInFailure, autoRedirect } = useAuth();
  const [tokenReady, setTokenReady] = useState(false);
  const [userSettings, setUserSettings] = useState<UserSettingsResponseModel | undefined>();
  const [myOrg, setMyOrg] = useState<MyOrganization | undefined>();
  const location = useLocation();

  // Fetch user info. API calls get their token from the signed-in session on
  // every request, so nothing here holds on to one.
  useEffect(() => {
    if (isAuthenticated) {
      authenticationApi.getMe()
        .then(async userInfo => {
          setUserSettings(userInfo.settings);
          // The root redirect emits slug-shaped URLs, and the slug is not on the
          // user payload - only the organization id is.
          const me = await organizationsApi.getMyOrgs();
          const org = (me.organizations ?? []).find(o => o.id === userInfo.organization_id);
          if (org) {
            setMyOrg({ orgId: org.id, slug: org.name, displayName: org.display_name || org.name });
          }
          setTokenReady(true);
        })
        .catch(error => {
          console.error('Failed to fetch token or user info:', error);
          setTokenReady(true);
        });
    }
  }, [isAuthenticated]);

  if (isLoading) {
    return <div className="flex items-center justify-center h-screen">Loading...</div>;
  }

  // The consent screen a connected app sends people to. It stands on its own,
  // outside the app shell, and is decided before sign-in: a link without a
  // request is an error for anyone. Signing in happens below as for any other
  // URL, and comes back here, because both sign-in methods return to the URL
  // they started on.
  const consentRoute = decideConsentRoute(location, isAuthenticated);
  if (consentRoute?.kind === 'error') {
    return <ConsentLinkError message={consentRoute.message} />;
  }
  if (consentRoute?.kind === 'consent') {
    return <ConnectedAppConsent authorizationRequestId={consentRoute.authorizationRequestId} />;
  }

  if (!isAuthenticated) {
    // Password sign-in renders a form; OIDC sends the browser to the identity
    // provider, unless the last attempt failed or the person signed out.
    if (signInMethod === 'password') {
      return <Login />;
    }
    if (signInFailure || !autoRedirect) {
      return <OidcSignIn />;
    }
    return <RedirectToIdentityProvider loginWithRedirect={loginWithRedirect} />;
  }

  if (!tokenReady) {
    return <div className="flex items-center justify-center h-screen">Setting up authentication...</div>;
  }

  return (
    <UserSettingsProvider initialSettings={userSettings}>
      <ThemeProvider>
      {/* The shell needs the user's organization and its application groups on
          every page, including Preferences, which lives outside the
          organization's part of the URL. */}
      <MyOrganizationProvider organization={myOrg}>
      <ApplicationGroupsProvider orgId={myOrg?.orgId}>
      <Routes>
        <Route path="/" element={<Layout />}>
          <Route index element={<RootRedirect orgSlug={myOrg?.slug ?? ''} />} />
          <Route path="settings" element={<UserSettings />} />

          {/* UUID-shaped organization URLs. Not a deprecation shim - the API
              redirects here after a GitHub App installation and knows nothing
              about slugs. See LegacyOrgRedirect. */}
          <Route path="organizations/:orgId/*" element={<LegacyOrgRedirect />} />

          {/* Everything organization-scoped. The slug lives only in the address
              bar; OrganizationProvider resolves it to the id the API wants, and
              withholds children until it has. */}
          <Route
            path="orgs/:orgSlug"
            element={
              <OrganizationProvider>
                <Outlet />
              </OrganizationProvider>
            }
          >
          <Route path="settings" element={<OrganizationDetail />} />
          <Route path="application-groups" element={<ApplicationGroups />} />
          <Route path="application-groups/new" element={<ApplicationGroups />} />
          <Route path="application-groups/:appGroupId/edit" element={<ApplicationGroups />} />
          <Route path="application-groups/:appGroupId/applications" element={<Applications />} />
          <Route path="application-groups/:appGroupId/applications/new" element={<Applications />} />
          {/* One application, with its sections as tabs. Each tab is a route
              of its own, so it can be linked to and the back button moves
              between them; the header and tab bar come from the layout. */}
          <Route path="application-groups/:appGroupId/applications/:applicationId" element={<ApplicationLayout />}>
            <Route index element={<ApplicationOverview />} />
            {/* The deploy form is a dialog over the overview, not a page of
                its own: picking targets means reading what is live on them. */}
            <Route path="new-deploy" element={<ApplicationOverview />} />
            <Route path="deploys" element={<Deploys />} />
            <Route path="versions" element={<Versions />} />
            <Route path="versions/new" element={<Versions />} />
            <Route path="versions/:versionId/edit" element={<Versions />} />
            <Route path="versions/:versionId/deploys" element={<Deploys />} />
            <Route path="step-sequence" element={<StepSequenceEditorPage />} />
            <Route path="variables" element={<TargetVariables />} />
            <Route path="open-values" element={<OpenValues />} />
            <Route path="secrets" element={<Secrets />} />
            <Route path="secrets/new" element={<Secrets />} />
            <Route path="secrets/:secretId/edit" element={<Secrets />} />
            <Route path="settings" element={<ApplicationSettings />} />
          </Route>
          {/* Outside the tabs on purpose: a drill-down into one deploy. */}
          <Route path="secrets" element={<Secrets />} />
          <Route path="secrets/new" element={<Secrets />} />
          <Route path="secrets/:secretId/edit" element={<Secrets />} />
          <Route path="application-groups/:appGroupId/secrets" element={<Secrets />} />
          <Route path="application-groups/:appGroupId/secrets/new" element={<Secrets />} />
          <Route path="application-groups/:appGroupId/secrets/:secretId/edit" element={<Secrets />} />
          <Route path="application-groups/:appGroupId/applications/:applicationId/effective-secrets" element={<EffectiveSecrets />} />
          <Route path="application-groups/:appGroupId/applications/:applicationId/deploys/:deployId" element={<DeployDetail />} />
          <Route path="dimension-groups" element={<DimensionGroups />} />
          <Route path="dimension-groups/new" element={<DimensionGroups />} />
          <Route path="dimension-groups/:dimensionGroupId/edit" element={<DimensionGroups />} />
          <Route path="dimension-groups/:dimensionGroupId/combinations" element={<DimensionGroups />} />
          <Route path="users" element={<Users />} />
          <Route path="users/new" element={<Users />} />
          <Route path="users/:userId/edit" element={<Users />} />
          <Route path="secret-backends" element={<SecretBackends />} />
          <Route path="secret-backends/new" element={<SecretBackends />} />
          <Route path="api-keys" element={<APIKeys />} />
          <Route path="api-keys/new" element={<APIKeys />} />
          <Route path="satellites" element={<Satellites />} />
          <Route path="satellites/:satelliteId/jobs" element={<SatelliteJobs />} />
          <Route path="step-type-registry" element={<StepTypeRegistries />} />
          <Route path="step-type-registry/new" element={<StepTypeRegistries />} />
          <Route path="step-type-registry/:stepTypeRegistryId" element={<StepTypeRegistryEditorPage />} />
          <Route path="github/callback" element={<GitHubCallback />} />
          </Route>
        </Route>
      </Routes>
      </ApplicationGroupsProvider>
      </MyOrganizationProvider>
      </ThemeProvider>
    </UserSettingsProvider>
  );
}

export default App;
