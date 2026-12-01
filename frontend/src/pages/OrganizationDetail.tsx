import { useState, useEffect, FormEvent } from 'react';
import { useParams, useNavigate, Link } from 'react-router-dom';
import { organizationsApi, connectionsApi } from '../api/config';
import GitHubInstallButton from '../components/GitHubInstallButton';
import { Card } from '../components/UI/Card';
import type {
  OrganizationDetailResponseModel,
  ConnectionListResponseModel
} from '../generated/src/models';
import { useOrganization } from '../org/OrganizationContext';

interface FormData {
  name: string;
  display_name: string;
}

export default function OrganizationDetail() {
  const { orgId, slug: orgSlug } = useOrganization();
  
  const navigate = useNavigate();
  const [organization, setOrganization] = useState<OrganizationDetailResponseModel | null>(null);
  const [connections, setConnections] = useState<ConnectionListResponseModel[]>([]);
  const [loading, setLoading] = useState(true);
  const [editing, setEditing] = useState(false);
  const [formData, setFormData] = useState<FormData>({ name: '', display_name: '' });

  useEffect(() => {
    loadOrganization();
    loadConnections();
  }, [orgId]);

  const loadOrganization = async () => {
    if (!orgId) return;
    try {
      const data = await organizationsApi.getOrganization({ organizationId: orgId });
      setOrganization(data);
      setFormData({ name: data.name || '', display_name: data.display_name || '' });
    } catch (error) {
      alert('Failed to load organization: ' + (error as Error).message);
    } finally {
      setLoading(false);
    }
  };

  const loadConnections = async () => {
    if (!orgId) return;
    try {
      const data = await connectionsApi.listConnections({ orgId });
      setConnections(data);
    } catch (error) {
      console.error('Failed to load connections:', error);
    }
  };

  const handleUpdate = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (!orgId) return;
    try {
      await organizationsApi.updateOrganization({
        organizationId: orgId,
        updateOrganizationRequestModel: formData
      });
      setEditing(false);
      loadOrganization();
    } catch (error) {
      alert('Failed to update organization: ' + (error as Error).message);
    }
  };

  const handleDelete = async () => {
    if (!confirm('Are you sure you want to delete this organization?')) return;
    if (!orgId) return;
    try {
      await organizationsApi.deleteOrganization({ organizationId: orgId });
      navigate('/');
    } catch (error) {
      alert('Failed to delete organization: ' + (error as Error).message);
    }
  };

  const handleDeleteConnection = async (connectionId: string) => {
    if (!confirm('Are you sure you want to delete this connection?')) return;
    if (!orgId) return;
    try {
      await connectionsApi.deleteConnection({ orgId, connectionId });
      loadConnections();
    } catch (error) {
      alert('Failed to delete connection: ' + (error as Error).message);
    }
  };

  const getConnectionIcon = (type: string) => {
    if (type === 'github') {
      return (
        <svg className="w-6 h-6" viewBox="0 0 24 24" fill="currentColor">
          <path d="M12 0C5.37 0 0 5.37 0 12c0 5.31 3.435 9.795 8.205 11.385.6.105.825-.255.825-.57 0-.285-.015-1.23-.015-2.235-3.015.555-3.795-.735-4.035-1.41-.135-.345-.72-1.41-1.23-1.695-.42-.225-1.02-.78-.015-.795.945-.015 1.62.87 1.845 1.23 1.08 1.815 2.805 1.305 3.495.99.105-.78.42-1.305.765-1.605-2.67-.3-5.46-1.335-5.46-5.925 0-1.305.465-2.385 1.23-3.225-.12-.3-.54-1.53.12-3.18 0 0 1.005-.315 3.3 1.23.96-.27 1.98-.405 3-.405s2.04.135 3 .405c2.295-1.56 3.3-1.23 3.3-1.23.66 1.65.24 2.88.12 3.18.765.84 1.23 1.905 1.23 3.225 0 4.605-2.805 5.625-5.475 5.925.435.375.81 1.095.81 2.22 0 1.605-.015 2.895-.015 3.3 0 .315.225.69.825.57A12.02 12.02 0 0024 12c0-6.63-5.37-12-12-12z"/>
        </svg>
      );
    }
    return null;
  };

  if (loading) {
    return <div className="text-center py-8">Loading...</div>;
  }

  if (!organization) {
    return <div className="text-center py-8">Organization not found</div>;
  }

  return (
    <div>
      <div className="flex justify-between items-center mb-6">
        <div>
          <h1 className="text-title font-semibold text-ink">Administration</h1>
          <p className="text-ui text-muted mt-1">{organization.display_name}</p>
        </div>
        <div className="space-x-2">
          <button
            onClick={() => setEditing(!editing)}
            className="h-[30px] inline-flex items-center rounded-ui-lg bg-accent px-3 text-ui font-semibold text-accent-ink hover:brightness-105"
          >
            {editing ? 'Cancel' : 'Edit'}
          </button>
          <button
            onClick={handleDelete}
            className="px-4 py-2 bg-err-bg text-err-text border border-err-border rounded-md hover:brightness-95"
          >
            Delete
          </button>
        </div>
      </div>

      <div className="grid gap-4 sm:grid-cols-3 mb-6">
        {[
          { to: `/orgs/${orgSlug}/users`, name: 'Members', blurb: 'Who can sign in to this organization' },
          { to: `/orgs/${orgSlug}/api-keys`, name: 'API Keys', blurb: 'Programmatic access, and what satellites authenticate with' },
          { to: `/orgs/${orgSlug}/satellites`, name: 'Satellites', blurb: 'The workers that run deploy steps' },
          { to: `/orgs/${orgSlug}/secret-backends`, name: 'Secret Backends', blurb: 'Where secrets live, and which stores this organization declared' }
        ].map((destination) => (
          <Link key={destination.to} to={destination.to} className="block h-full">
            <Card className="h-full hover:shadow-md transition-shadow">
              <span className="block font-medium text-ink">{destination.name}</span>
              <span className="block text-ui text-muted mt-1">{destination.blurb}</span>
            </Card>
          </Link>
        ))}
      </div>

      {editing ? (
        <div className="mb-6 p-4 bg-panel rounded-lg shadow">
          <form onSubmit={handleUpdate} className="space-y-4">
            <div>
              <label className="block text-ui font-medium text-dim">Name</label>
              {/* The name is the organization's URL slug and is immutable, so it
                  is shown for reference rather than offered for editing. */}
              <input
                type="text"
                value={formData.name}
                readOnly
                disabled
                className="mt-1 block w-full rounded-md border border-line bg-panel-2 px-3 py-2 text-muted font-mono text-ui"
              />
              <p className="mt-1 text-ui-sm text-muted">
                Used in URLs and cannot be changed. Edit the display name instead.
              </p>
            </div>
            <div>
              <label className="block text-ui font-medium text-dim">Display Name</label>
              <input
                type="text"
                value={formData.display_name}
                onChange={(e) => setFormData({ ...formData, display_name: e.target.value })}
                className="mt-1 block w-full rounded-md border border-line px-3 py-2"
                required
              />
            </div>
            <button
              type="submit"
              className="px-4 py-2 bg-ok-bg text-ok-text border border-ok-border rounded-md hover:brightness-95"
            >
              Update
            </button>
          </form>
        </div>
      ) : (
        <div className="space-y-6">
          <div className="bg-panel shadow rounded-lg p-6">
            <dl className="space-y-4">
              <div>
                <dt className="text-ui font-medium text-muted">ID</dt>
                <dd className="mt-1 text-ui text-ink">{organization.id}</dd>
              </div>
              <div>
                <dt className="text-ui font-medium text-muted">Name</dt>
                <dd className="mt-1 text-ui text-ink">{organization.name}</dd>
              </div>
              <div>
                <dt className="text-ui font-medium text-muted">Display Name</dt>
                <dd className="mt-1 text-ui text-ink">{organization.display_name}</dd>
              </div>
            </dl>
          </div>

          <div className="bg-panel shadow rounded-lg p-6">
            <h2 className="text-ui-lg font-semibold text-ink mb-4">Connections</h2>

            {/* Existing Connections */}
            {connections.length > 0 && (
              <div className="mb-6">
                <h3 className="text-ui font-medium text-dim mb-3">Active Connections</h3>
                <div className="space-y-2">
                  {connections.map((connection) => (
                    <div
                      key={connection.id}
                      className="flex items-center justify-between p-3 border border-line rounded-md hover:bg-panel-2"
                    >
                      <div className="flex items-center space-x-3">
                        <div className="text-dim">
                          {getConnectionIcon(connection.type)}
                        </div>
                        <div>
                          <div className="font-medium text-ink">{connection.name}</div>
                          <div className="text-ui-sm text-muted capitalize">{connection.type}</div>
                        </div>
                      </div>
                      <button
                        onClick={() => handleDeleteConnection(connection.id)}
                        className="px-3 py-1 text-ui bg-err-bg text-err-text border border-err-border rounded-md hover:brightness-95"
                      >
                        Delete
                      </button>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {/* Add New Connections */}
            <div className="space-y-4">
              <h3 className="text-ui font-medium text-dim">Add New Connection</h3>
              <div>
                <div className="text-ui-sm text-dim mb-2">GitHub</div>
                <GitHubInstallButton orgId={orgId!} />
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
