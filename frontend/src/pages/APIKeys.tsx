import { useState, useEffect, FormEvent } from 'react';
import { useParams, useNavigate, useLocation, Link } from 'react-router-dom';
import { apiKeysApi } from '../api/config';
import type { APIKeyListResponseModel, CreateAPIKeyResponseModel } from '../generated/src/models';
import { Button } from '../components/UI/Button';
import { CopyButton } from '../components/UI/CopyButton';
import { Card } from '../components/UI/Card';
import { Input } from '../components/UI/Input';
import { Table, Thead, Tbody, Tr, Th, Td } from '../components/UI/Table';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDateTime } from '../utils/datetime';
import { useOrganization } from '../org/OrganizationContext';

interface FormData {
  name: string;
  expires_at: string;
}

type ViewMode = 'list' | 'new';

export default function APIKeys() {
  const { orgId, slug: orgSlug } = useOrganization();
  
  const navigate = useNavigate();
  const location = useLocation();

  if (!orgId) {
    return <div className="text-center py-8 text-muted">Invalid organization</div>;
  }

  // Determine view mode from URL
  const getViewMode = (): ViewMode => {
    if (location.pathname.endsWith('/new')) return 'new';
    return 'list';
  };
  const viewMode = getViewMode();

  const [apiKeys, setApiKeys] = useState<APIKeyListResponseModel[]>([]);
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [formData, setFormData] = useState<FormData>({ name: '', expires_at: '' });
  const [newlyCreatedKey, setNewlyCreatedKey] = useState<CreateAPIKeyResponseModel | null>(null);

  const basePath = `/orgs/${orgSlug}/api-keys`;

  useEffect(() => {
    loadData();
  }, [orgId, viewMode]);

  const loadData = async () => {
    setLoading(true);
    try {
      if (viewMode === 'list') {
        const data = await apiKeysApi.listApiKeys({ orgId });
        setApiKeys(data || []);
      } else if (viewMode === 'new') {
        setFormData({ name: '', expires_at: '' });
        setNewlyCreatedKey(null);
      }
    } catch (error) {
      alert('Failed to load API keys: ' + (error as Error).message);
    } finally {
      setLoading(false);
    }
  };

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (!formData.name.trim()) {
      alert('Please enter a name for the API key');
      return;
    }

    try {
      setSubmitting(true);
      const result = await apiKeysApi.createApiKey({
        orgId,
        createAPIKeyRequestModel: {
          name: formData.name,
          expires_at: formData.expires_at || undefined,
        },
      });
      setNewlyCreatedKey(result);
    } catch (error) {
      alert('Failed to create API key: ' + (error as Error).message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleDelete = async (id: string) => {
    if (!confirm('Are you sure you want to delete this API key? This action cannot be undone.')) return;
    try {
      await apiKeysApi.deleteApiKey({ orgId, apiKeyId: id });
      loadData();
    } catch (error) {
      alert('Failed to delete API key: ' + (error as Error).message);
    }
  };

  const { settings } = useUserSettings();
  const fmtDate = (dateStr: string | undefined) => formatDateTime(dateStr, settings);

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
            ← Back to API Keys
          </Link>
        </div>
      )}

      <div className="flex justify-between items-center mb-6">
        <div>
          <h1 className="text-title font-semibold text-ink">
            {viewMode === 'new' ? 'Create API Key' : 'API Keys'}
          </h1>
          {viewMode === 'list' && (
            <p className="text-muted text-ui mt-1">
              Manage API keys for programmatic access to your organization
            </p>
          )}
        </div>
        {viewMode === 'list' && (
          <Button onClick={() => navigate(`${basePath}/new`)}>
            Create API Key
          </Button>
        )}
      </div>

      {viewMode === 'new' && newlyCreatedKey && (
        <Card className="mb-6 border-ok-border bg-ok-bg">
          <div className="space-y-4">
            <div className="flex items-center gap-2">
              <svg className="w-5 h-5 text-ok-text" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z" />
              </svg>
              <h3 className="text-ui-lg font-semibold text-ok-text">API Key Created Successfully</h3>
            </div>
            <div className="p-4 bg-panel rounded-lg border border-ok-border">
              <p className="text-ui text-dim mb-2">
                <strong>Important:</strong> Copy your API key now. You won't be able to see it again!
              </p>
              <div className="flex items-center gap-2">
                <code className="flex-1 p-3 bg-chip rounded font-mono text-ui break-all">
                  {newlyCreatedKey.key}
                </code>
                <CopyButton value={newlyCreatedKey.key} className="whitespace-nowrap px-3 py-2 text-ui" />
              </div>
            </div>
            <div className="text-ui text-dim">
              <p><strong>Name:</strong> {newlyCreatedKey.name}</p>
              <p><strong>Key Prefix:</strong> {newlyCreatedKey.key_prefix}...</p>
              <p><strong>Created:</strong> {fmtDate(newlyCreatedKey.created_at)}</p>
              {newlyCreatedKey.expires_at && (
                <p><strong>Expires:</strong> {fmtDate(newlyCreatedKey.expires_at)}</p>
              )}
            </div>
            <Button onClick={() => navigate(basePath)}>
              Done
            </Button>
          </div>
        </Card>
      )}

      {viewMode === 'new' && !newlyCreatedKey && (
        <Card className="mb-6">
          <form onSubmit={handleSubmit} className="space-y-4">
            <Input
              label="Name"
              type="text"
              value={formData.name}
              onChange={(e) => setFormData({ ...formData, name: e.target.value })}
              required
              placeholder="e.g., CI/CD Pipeline, Development"
            />
            <Input
              label="Expiration Date (optional)"
              type="datetime-local"
              value={formData.expires_at}
              onChange={(e) => setFormData({ ...formData, expires_at: e.target.value })}
              placeholder="Leave empty for no expiration"
            />
            <p className="text-ui text-muted">
              Leave expiration empty to create a key that never expires.
            </p>
            <div className="flex justify-end gap-2">
              <Button variant="secondary" type="button" onClick={() => navigate(basePath)} disabled={submitting}>
                Cancel
              </Button>
              <Button type="submit" disabled={submitting}>
                {submitting ? 'Creating...' : 'Create API Key'}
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
                <Th>Key Prefix</Th>
                <Th>Status</Th>
                <Th>Created</Th>
                <Th>Last Used</Th>
                <Th>Expires</Th>
                <Th align="right">Actions</Th>
              </Tr>
            </Thead>
            <Tbody>
              {apiKeys.map((apiKey) => (
                <Tr key={apiKey.id}>
                  <Td className="font-medium text-ink">{apiKey.name}</Td>
                  <Td className="font-mono text-ui text-muted">{apiKey.key_prefix}...</Td>
                  <Td>
                    <span className={`px-2 py-1 text-ui-sm rounded-full ${
                      apiKey.is_active
                        ? 'bg-ok-bg text-ok-text'
                        : 'bg-err-bg text-err-text'
                    }`}>
                      {apiKey.is_active ? 'Active' : 'Inactive'}
                    </span>
                  </Td>
                  <Td className="text-muted text-ui">{fmtDate(apiKey.created_at)}</Td>
                  <Td className="text-muted text-ui">{fmtDate(apiKey.last_used_at)}</Td>
                  <Td className="text-muted text-ui">{fmtDate(apiKey.expires_at)}</Td>
                  <Td align="right">
                    <Button
                      variant="ghost"
                      size="sm"
                      className="text-err-text hover:bg-err-bg"
                      onClick={() => handleDelete(apiKey.id)}
                    >
                      Delete
                    </Button>
                  </Td>
                </Tr>
              ))}
              {apiKeys.length === 0 && (
                <Tr>
                  <Td className="text-center text-muted py-8" colSpan={7} align="center">
                    No API keys found. Create one to get started.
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
