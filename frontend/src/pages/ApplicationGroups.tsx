import { useState, useEffect, FormEvent } from 'react';
import { useParams, useNavigate, useLocation, Link } from 'react-router-dom';
import { applicationGroupsApi } from '../api/config';
import { Button } from '../components/UI/Button';
import { Card } from '../components/UI/Card';
import { Input } from '../components/UI/Input';
import { Table, Thead, Tbody, Tr, Th, Td } from '../components/UI/Table';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { useApplicationGroups } from '../contexts/ApplicationGroupsContext';
import DefaultStarButton from '../components/DefaultStarButton';
import { useOrganization } from '../org/OrganizationContext';

interface FormData {
  name: string;
}

type ViewMode = 'list' | 'new' | 'edit';

export default function ApplicationGroups() {
  const { orgId, slug: orgSlug } = useOrganization();
  const { appGroupId } = useParams<{ appGroupId: string }>();
  const navigate = useNavigate();
  const location = useLocation();

  // Determine view mode from URL
  const getViewMode = (): ViewMode => {
    if (location.pathname.endsWith('/new')) return 'new';
    if (location.pathname.endsWith('/edit')) return 'edit';
    return 'list';
  };
  const viewMode = getViewMode();

  const { settings, setDefaultLocation } = useUserSettings();
  const { groups, isLoading: groupsLoading, refresh: refreshGroups } = useApplicationGroups();
  const [formLoading, setFormLoading] = useState(false);
  const [formData, setFormData] = useState<FormData>({ name: '' });

  // The list is shared state; only the edit form still fetches for itself.
  const loading = viewMode === 'list' ? groupsLoading : formLoading;

  const basePath = `/orgs/${orgSlug}/application-groups`;

  useEffect(() => {
    loadData();
  }, [orgId, viewMode, appGroupId]);

  const loadData = async () => {
    if (!orgId) return;
    if (viewMode === 'list') return;

    setFormLoading(true);
    try {
      if (viewMode === 'edit' && appGroupId) {
        const detail = await applicationGroupsApi.getApplicationGroup({ orgId, applicationGroupId: appGroupId });
        setFormData({ name: detail.name || '' });
      } else if (viewMode === 'new') {
        setFormData({ name: '' });
      }
    } catch (error) {
      alert('Failed to load data: ' + (error as Error).message);
    } finally {
      setFormLoading(false);
    }
  };

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (!orgId) return;
    try {
      if (viewMode === 'edit' && appGroupId) {
        await applicationGroupsApi.updateApplicationGroup({
          orgId,
          applicationGroupId: appGroupId,
          updateApplicationGroupRequestModel: formData
        });
      } else {
        await applicationGroupsApi.createApplicationGroup({
          orgId,
          createApplicationGroupRequestModel: formData
        });
      }
      await refreshGroups();
      navigate(basePath);
    } catch (error) {
      alert('Failed to save application group: ' + (error as Error).message);
    }
  };

  const handleDelete = async (id: string) => {
    if (!confirm('Are you sure you want to delete this application group?')) return;
    if (!orgId) return;
    try {
      await applicationGroupsApi.deleteApplicationGroup({
        orgId,
        applicationGroupId: id
      });
      await refreshGroups();
    } catch (error) {
      alert('Failed to delete application group: ' + (error as Error).message);
    }
  };

  if (loading) {
    return <div className="text-center py-8 text-muted">Loading...</div>;
  }

  return (
    <div>
      {(viewMode === 'edit' || viewMode === 'new') && (
        <div className="mb-4">
          <Link
            to={basePath}
            className="text-accent-text hover:text-accent-text text-ui font-medium"
          >
            ← Back to Application Groups
          </Link>
        </div>
      )}

      <div className="flex justify-between items-center mb-6">
        <div>
          <h1 className="text-title font-semibold text-ink">
            {viewMode === 'new' && 'New Application Group'}
            {viewMode === 'edit' && 'Edit Application Group'}
            {viewMode === 'list' && 'Application Groups'}
          </h1>
          {viewMode === 'list' && (
            <p className="text-muted mt-1">Manage your application groups and their settings.</p>
          )}
        </div>
        {viewMode === 'list' && (
          <div className="flex items-center gap-2">
            {/* The organization's own secrets. Every scope's secrets are
                reached from that scope's own page, and this is the
                organization's page in that chain: an application group's are
                reached from its applications list, an application's from its
                detail page. See frontend/CONTEXT.md. */}
            <Button variant="secondary" onClick={() => navigate(`/orgs/${orgSlug}/secrets`)}>
              Organization Secrets
            </Button>
            <Button onClick={() => navigate(`${basePath}/new`)}>
              New Group
            </Button>
          </div>
        )}
      </div>

      {(viewMode === 'new' || viewMode === 'edit') && (
        <Card className="mb-6">
          <form onSubmit={handleSubmit} className="space-y-4">
            <div className="max-w-md">
              <Input
                label="Name"
                type="text"
                value={formData.name}
                onChange={(e) => setFormData({ ...formData, name: e.target.value })}
                required
                placeholder="e.g. Frontend Apps"
              />
            </div>
            <div className="flex justify-end gap-2">
              <Button variant="secondary" type="button" onClick={() => navigate(basePath)}>
                Cancel
              </Button>
              <Button type="submit">
                {viewMode === 'edit' ? 'Update Group' : 'Create Group'}
              </Button>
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
                <Th>ID</Th>
                <Th align="right">Actions</Th>
              </Tr>
            </Thead>
            <Tbody>
              {groups.map((group) => (
                <Tr key={group.id}>
                  <Td>
                    <div className="flex items-center gap-1">
                      <Link
                        to={`/orgs/${orgSlug}/application-groups/${group.id}/applications`}
                        className="text-accent-text hover:text-accent-text font-medium"
                      >
                        {group.name}
                      </Link>
                      <DefaultStarButton
                        isDefault={settings.default_location === `app-group:${group.id}`}
                        onClick={async () => {
                          await setDefaultLocation(`app-group:${group.id}`);
                        }}
                      />
                    </div>
                  </Td>
                  <Td className="font-mono text-ui-sm text-faint">{group.id}</Td>
                  <Td align="right">
                    <div className="flex justify-end items-center space-x-1">
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => navigate(`${basePath}/${group.id}/edit`)}
                      >
                        Edit
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        className="text-err-text hover:bg-err-bg"
                        onClick={() => handleDelete(group.id)}
                      >
                        Delete
                      </Button>
                    </div>
                  </Td>
                </Tr>
              ))}
              {groups.length === 0 && (
                <Tr>
                  <Td className="text-center text-muted py-8" colSpan={3} align="center">
                    No application groups found. Create one to get started.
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
