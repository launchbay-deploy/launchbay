import React, { useState, useEffect, FormEvent } from 'react';
import { useParams, useNavigate, useLocation, Link } from 'react-router-dom';
import { applicationsApi, dimensionGroupsApi } from '../api/config';
import type { ApplicationListResponseModel, DimensionGroupListResponseModel, ApplicationDetailResponseModel } from '../generated/src/models';
import { Button, buttonClassName } from '../components/UI/Button';
import { Card } from '../components/UI/Card';
import { Input } from '../components/UI/Input';
import { Select } from '../components/UI/Select';
import { Table, Thead, Tbody, Tr, Th, Td } from '../components/UI/Table';
import { useUserSettings } from '../contexts/UserSettingsContext';
import DefaultStarButton from '../components/DefaultStarButton';
import { useOrganization } from '../org/OrganizationContext';
import { useApplicationGroups } from '../contexts/ApplicationGroupsContext';
import { responseDetail } from '../api/responseStatus';
import { refusedAsChanged } from '../api/listDelete';

interface ApplicationFormData {
  name: string;
  dimension_group_id: string;
}

interface ApplicationWithDeployments extends ApplicationListResponseModel {
  deploymentDetails?: ApplicationDetailResponseModel;
}

type ViewMode = 'list' | 'new';

export default function Applications() {
  const { orgId, slug: orgSlug } = useOrganization();
  // The sidebar tree shows this group's applications from the shared cache.
  const { refreshApplications } = useApplicationGroups();
  const { appGroupId } = useParams<{ appGroupId: string }>();
  const navigate = useNavigate();
  const location = useLocation();

  if (!orgId || !appGroupId) {
    return <div className="text-center py-8">Invalid parameters</div>;
  }

  // Determine view mode from URL
  const getViewMode = (): ViewMode => {
    if (location.pathname.endsWith('/new')) return 'new';
    return 'list';
  };
  const viewMode = getViewMode();

  const { settings, setDefaultLocation } = useUserSettings();
  const [applications, setApplications] = useState<ApplicationWithDeployments[]>([]);
  const [dimensionGroups, setDimensionGroups] = useState<DimensionGroupListResponseModel[]>([]);
  const [loading, setLoading] = useState<boolean>(true);
  const [formData, setFormData] = useState<ApplicationFormData>({ name: '', dimension_group_id: '' });

  const basePath = `/orgs/${orgSlug}/application-groups/${appGroupId}/applications`;

  useEffect(() => {
    loadData();
  }, [orgId, appGroupId, viewMode]);

  const loadData = async (): Promise<void> => {
    setLoading(true);
    try {
      // Always load dimension groups for the form
      const dimGroups = await dimensionGroupsApi.listDimensionGroups({ orgId });
      setDimensionGroups(dimGroups || []);

      if (viewMode === 'list') {
        const apps = await applicationsApi.listApplications({ orgId, appGroupId });

        // Fetch deployment details for each application
        const appsWithDeployments: ApplicationWithDeployments[] = await Promise.all(
          (apps || []).map(async (app) => {
            try {
              const details = await applicationsApi.getApplication({
                orgId,
                appGroupId,
                applicationId: app.id!
              });
              return { ...app, deploymentDetails: details };
            } catch (error) {
              console.error(`Failed to load deployment details for ${app.id}:`, error);
              return app;
            }
          })
        );
        setApplications(appsWithDeployments);
      } else if (viewMode === 'new') {
        setFormData({ name: '', dimension_group_id: '' });
      }
    } catch (error: any) {
      alert('Failed to load data: ' + error.message);
    } finally {
      setLoading(false);
    }
  };

  const handleSubmit = async (e: FormEvent<HTMLFormElement>): Promise<void> => {
    e.preventDefault();
    try {
      await applicationsApi.createApplication({
        orgId,
        appGroupId,
        createApplicationRequestModel: formData
      });
      if (appGroupId) void refreshApplications(appGroupId);
      navigate(basePath);
    } catch (error: unknown) {
      alert('Failed to save application: ' + (await responseDetail(error)));
    }
  };

  const handleDelete = async (app: ApplicationWithDeployments): Promise<void> => {
    if (!confirm(`Delete ${app.name}? Its versions, deploy history, step sequence, target variables and secrets are deleted with it. This cannot be undone.`)) return;
    try {
      // Delete the application as this list shows it, not whatever is stored now.
      await applicationsApi.deleteApplication({ orgId, appGroupId, applicationId: app.id, ifMatch: app.etag });
      if (appGroupId) void refreshApplications(appGroupId);
      loadData();
    } catch (error: any) {
      if (refusedAsChanged(error, app.name, loadData)) return;
      // A deploy that has not finished refuses it, naming the deploy.
      alert('Failed to delete application: ' + (await responseDetail(error)));
    }
  };

  if (loading) {
    return <div className="text-center py-8 text-muted">Loading...</div>;
  }

  return (
    <div>
      {viewMode === 'new' && (
        <div className="mb-4">
          <Link
            to={basePath}
            className="text-accent-text hover:text-accent-text text-ui font-medium"
          >
            ← Back to Applications
          </Link>
        </div>
      )}

      <div className="flex justify-between items-center mb-6">
        <div>
          <h1 className="text-title font-semibold text-ink">
            {viewMode === 'new' && 'New Application'}
            {viewMode === 'list' && 'Applications'}
          </h1>
        </div>
        {viewMode === 'list' && (
          <div className="flex gap-2">
            <Link
              to={`/orgs/${orgSlug}/application-groups/${appGroupId}/secrets`}
              className={buttonClassName('secondary')}
            >
              Secrets
            </Link>
            <Button onClick={() => navigate(`${basePath}/new`)}>
              New Application
            </Button>
          </div>
        )}
      </div>

      {viewMode === 'new' && (
        <Card className="mb-6">
          <form onSubmit={handleSubmit} className="space-y-4">
            <Input
              label="Name"
              type="text"
              value={formData.name}
              onChange={(e) => setFormData({ ...formData, name: e.target.value })}
              required
              placeholder="Application name"
            />
            <Select
              label="Dimension Group"
              value={formData.dimension_group_id}
              onChange={(e) => setFormData({ ...formData, dimension_group_id: e.target.value })}
              required
            >
              <option value="">Select...</option>
              {dimensionGroups.map((dg) => (
                <option key={dg.id} value={dg.id}>{dg.name}</option>
              ))}
            </Select>
            <div className="flex justify-end gap-2">
              <Button variant="secondary" type="button" onClick={() => navigate(basePath)}>
                Cancel
              </Button>
              <Button type="submit">Create</Button>
            </div>
          </form>
        </Card>
      )}

      {viewMode === 'list' && (
        <Card noPadding>
          <Table>
            <Thead>
              <Tr>
                <Th>Name</Th>
                <Th>Deployed Versions</Th>
                <Th>ID</Th>
                <Th align="right">Actions</Th>
              </Tr>
            </Thead>
            <Tbody>
              {applications.map((app) => {
                // Extract unique deployed versions with their dimensions
                const versionDimensionsMap = new Map<string, Array<Record<string, string>>>();
                const currentlyExecutingCount = app.deploymentDetails?.currently_executing?.length || 0;

                if (app.deploymentDetails?.current_deployed_versions) {
                  app.deploymentDetails.current_deployed_versions.forEach((deployment: any) => {
                    if (deployment.version) {
                      const existingDimensions = versionDimensionsMap.get(deployment.version) || [];
                      existingDimensions.push(deployment.dimensions);
                      versionDimensionsMap.set(deployment.version, existingDimensions);
                    }
                  });
                }

                return (
                  <Tr key={app.id}>
                    <Td>
                      <div className="flex items-center gap-1">
                        <Link
                          to={`/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${app.id}`}
                          className="text-accent-text hover:text-accent-text font-medium"
                        >
                          {app.name}
                        </Link>
                        <DefaultStarButton
                          isDefault={settings.default_location === `app:${app.id}`}
                          onClick={async () => {
                            await setDefaultLocation(`app:${app.id}`);
                          }}
                        />
                      </div>
                    </Td>
                    <Td>
                      <div className="flex flex-wrap gap-1 items-center">
                        {versionDimensionsMap.size > 0 ? (
                          Array.from(versionDimensionsMap.entries()).map(([version, dimensions]) => {
                            return (
                              <span
                                key={version}
                                className="relative group"
                              >
                                <span className="px-2 py-0.5 text-ui-sm font-mono bg-chip text-accent-text rounded cursor-pointer">
                                  {version}
                                </span>
                                <div className="absolute z-10 invisible group-hover:visible bg-ink text-canvas text-ui-sm rounded py-2 px-3 bottom-full left-1/2 transform -translate-x-1/2 mb-1 whitespace-nowrap">
                                  <div className="space-y-1">
                                    {dimensions.map((dim, idx) => (
                                      <div key={idx}>
                                        {Object.entries(dim).map(([key, value]) => `${key}: ${value}`).join(', ')}
                                      </div>
                                    ))}
                                  </div>
                                  <div className="absolute top-full left-1/2 transform -translate-x-1/2 border-4 border-transparent border-t-ink"></div>
                                </div>
                              </span>
                            );
                          })
                        ) : (
                          <span className="text-ui-sm text-faint">No deployments</span>
                        )}
                        {currentlyExecutingCount > 0 && (
                          <span className="px-2 py-0.5 text-ui-sm bg-chip text-purple rounded flex items-center gap-1">
                            <svg className="w-3 h-3 animate-spin" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                              <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15" />
                            </svg>
                            {currentlyExecutingCount} deploying
                          </span>
                        )}
                      </div>
                    </Td>
                    <Td className="font-mono text-ui-sm text-faint">{app.id}</Td>
                    <Td align="right">
                      <div className="flex justify-end items-center space-x-1">
                        {/* Renaming and reassigning live on the application's
                            own Settings tab. */}
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() => navigate(`${basePath}/${app.id}/settings`)}
                        >
                          Settings
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          className="text-err-text hover:bg-err-bg"
                          onClick={() => handleDelete(app)}
                        >
                          Delete
                        </Button>
                      </div>
                    </Td>
                  </Tr>
                );
              })}
              {applications.length === 0 && (
                <Tr>
                  <Td className="text-center text-muted py-8" colSpan={4} align="center">
                    No applications found. Create one to get started.
                  </Td>
                </Tr>
              )}
            </Tbody>
          </Table>
        </Card>
      )}
    </div>
  );
}
