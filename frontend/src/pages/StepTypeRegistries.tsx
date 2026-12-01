import { useState, useEffect, FormEvent } from 'react';
import { useParams, useNavigate, useLocation, Link } from 'react-router-dom';
import { stepTypeRegistryApi } from '../api/config';
import { refusedAsChanged } from '../api/listDelete';
import type { StepTypeRegistryListResponseModel, StepTypeEntrySpecSpec } from '../generated/src/models';
import { CreateStepTypeRegistryRequestModelTypeEnum } from '../generated/src/models';
import { Button } from '../components/UI/Button';
import { Card } from '../components/UI/Card';
import { Input } from '../components/UI/Input';
import { Table, Thead, Tbody, Tr, Th, Td } from '../components/UI/Table';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDate } from '../utils/datetime';
import { useOrganization } from '../org/OrganizationContext';

// Available step type implementations
const STEP_TYPE_OPTIONS = Object.values(CreateStepTypeRegistryRequestModelTypeEnum);

// Get default spec based on step type (includes discriminator 'type' field)
const getDefaultSpec = (stepType: string): StepTypeEntrySpecSpec => {
  switch (stepType) {
    case 'RunDockerContainerV1':
      return { type: 'RunDockerContainerV1', docker_image: 'example/image:latest' };
    case 'RunArgoWorkflowV1':
      return { type: 'RunArgoWorkflowV1', workflow_spec: {}, workflow_metadata: {} };
    case 'RunKubernetesPodV1':
      return { type: 'RunKubernetesPodV1', pod_spec: {}, pod_metadata: {} };
    default:
      return { type: 'RunDockerContainerV1', docker_image: 'example/image:latest' };
  }
};

interface FormData {
  name: string;
  type: string;
  version: string;
}

type ViewMode = 'list' | 'new';

export default function StepTypeRegistries() {
  const { orgId, slug: orgSlug } = useOrganization();
  
  const navigate = useNavigate();
  const location = useLocation();

  if (!orgId) {
    return <div className="text-center py-8 text-muted">Invalid organization</div>;
  }

  const { settings } = useUserSettings();

  // Determine view mode from URL
  const getViewMode = (): ViewMode => {
    if (location.pathname.endsWith('/new')) return 'new';
    return 'list';
  };
  const viewMode = getViewMode();

  const [registries, setRegistries] = useState<StepTypeRegistryListResponseModel[]>([]);
  const [loading, setLoading] = useState<boolean>(true);
  const [error, setError] = useState<string | null>(null);
  const [formData, setFormData] = useState<FormData>({ name: '', type: '', version: '1.0.0' });
  const [submitting, setSubmitting] = useState<boolean>(false);

  const basePath = `/orgs/${orgSlug}/step-type-registry`;

  useEffect(() => {
    loadData();
  }, [orgId, viewMode]);

  const loadData = async (): Promise<void> => {
    setLoading(true);
    try {
      if (viewMode === 'list') {
        const data = await stepTypeRegistryApi.listStepTypeRegistries({ orgId });
        setRegistries(data);
        setError(null);
      } else if (viewMode === 'new') {
        setFormData({ name: '', type: '', version: '1.0.0' });
      }
    } catch (err: any) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  };

  const handleSubmit = async (e: FormEvent<HTMLFormElement>): Promise<void> => {
    e.preventDefault();
    if (!formData.name || !formData.type || !formData.version) {
      alert('Please fill in all fields');
      return;
    }

    try {
      setSubmitting(true);
      const created = await stepTypeRegistryApi.createStepTypeRegistry({
        orgId,
        createStepTypeRegistryRequestModel: {
          name: formData.name,
          type: formData.type as CreateStepTypeRegistryRequestModelTypeEnum,
          version: formData.version,
          entry_spec: {
            spec: getDefaultSpec(formData.type),
            input_definition: [],
          },
        },
      });
      // Redirect to editor page to complete the spec
      navigate(`${basePath}/${created.id}`);
    } catch (err: any) {
      alert('Failed to create step type registry: ' + err.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleDelete = async (registry: StepTypeRegistryListResponseModel): Promise<void> => {
    if (!window.confirm('Are you sure you want to delete this step type registry?')) {
      return;
    }

    try {
      // Delete the version this list shows, not whatever is stored now.
      await stepTypeRegistryApi.deleteStepTypeRegistry({
        orgId,
        stepTypeRegistryId: registry.id,
        ifMatch: registry.etag,
      });
      loadData();
    } catch (err: any) {
      if (refusedAsChanged(err, `${registry.name} ${registry.version}`, loadData)) return;
      alert('Failed to delete step type registry: ' + err.message);
    }
  };

  if (loading) {
    return <div className="text-center py-8 text-muted">Loading...</div>;
  }

  if (error && viewMode === 'list') {
    return (
      <div className="text-center py-8">
        <div className="text-err-text">Error: {error}</div>
      </div>
    );
  }

  return (
    <div>
      {viewMode === 'new' && (
        <div className="mb-4">
          <Link
            to={basePath}
            className="text-accent-text hover:text-accent-text text-ui font-medium"
          >
            ← Back to Step Type Registry
          </Link>
        </div>
      )}

      <div className="flex justify-between items-center mb-6">
        <div>
          <h1 className="text-title font-semibold text-ink">
            {viewMode === 'new' && 'Create Step Type'}
            {viewMode === 'list' && 'Step Type Registry'}
          </h1>
        </div>
        {viewMode === 'list' && (
          <Button onClick={() => navigate(`${basePath}/new`)}>
            Create New
          </Button>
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
              placeholder="e.g., Deploy to Production"
            />
            <div>
              <label className="block text-ui font-medium text-dim mb-1">
                Type
              </label>
              <select
                value={formData.type}
                onChange={(e) => setFormData({ ...formData, type: e.target.value })}
                required
                className="w-full rounded-lg border-line px-3 py-2 text-ui focus:border-accent focus:ring-accent"
              >
                <option value="">Select implementation type...</option>
                {STEP_TYPE_OPTIONS.map((type) => (
                  <option key={type} value={type}>
                    {type}
                  </option>
                ))}
              </select>
            </div>
            <Input
              label="Version"
              type="text"
              value={formData.version}
              onChange={(e) => setFormData({ ...formData, version: e.target.value })}
              required
              placeholder="e.g., 1.0.0"
            />
            <div className="flex justify-end gap-2">
              <Button variant="secondary" type="button" onClick={() => navigate(basePath)} disabled={submitting}>
                Cancel
              </Button>
              <Button type="submit" disabled={submitting}>
                {submitting ? 'Creating...' : 'Create'}
              </Button>
            </div>
          </form>
        </Card>
      )}

      {viewMode === 'list' && registries.length === 0 && (
        <Card>
          <div className="text-center py-8">
            <p className="text-muted">No step type registries found.</p>
            <Button className="mt-4" onClick={() => navigate(`${basePath}/new`)}>
              Create Your First Registry
            </Button>
          </div>
        </Card>
      )}

      {viewMode === 'list' && registries.length > 0 && (
        <Card noPadding>
          <Table>
            <Thead>
              <Tr>
                <Th>Name</Th>
                <Th>Type</Th>
                <Th>Version</Th>
                <Th>Created</Th>
                <Th align="right">Actions</Th>
              </Tr>
            </Thead>
            <Tbody>
              {registries.map((registry) => (
                <Tr key={registry.id}>
                  <Td className="font-medium text-ink">{registry.name}</Td>
                  <Td className="text-muted">{registry.type}</Td>
                  <Td className="text-muted">{registry.version}</Td>
                  <Td className="text-muted">
                    {formatDate(registry.created_at, settings)}
                  </Td>
                  <Td align="right">
                    <div className="flex justify-end space-x-2">
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => navigate(`/orgs/${orgSlug}/step-type-registry/${registry.id}`)}
                      >
                        Edit Spec
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        className="text-err-text hover:bg-err-bg"
                        onClick={() => handleDelete(registry)}
                      >
                        Delete
                      </Button>
                    </div>
                  </Td>
                </Tr>
              ))}
            </Tbody>
          </Table>
        </Card>
      )}
    </div>
  );
}
