import { useState, useEffect, Fragment, FormEvent } from 'react';
import { useNavigate, useLocation, Link } from 'react-router-dom';
import { secretsApi } from '../api/config';
import type {
  SecretBackendResponseModel,
  SecretBackendTypeResponseModel,
  SecretListResponseModel
} from '../generated/src/models';
import { Button } from '../components/UI/Button';
import { Card } from '../components/UI/Card';
import { Input } from '../components/UI/Input';
import { Select } from '../components/UI/Select';
import { Table, Thead, Tbody, Tr, Th, Td, useSortedRows } from '../components/UI/Table';
import { useOrganization } from '../org/OrganizationContext';
import { readApiError } from '../utils/apiError';
import { SatelliteSettings, resolveSettingNames } from '../components/SatelliteSettings';

type ViewMode = 'list' | 'new';

/** What deleting one would leave behind, fetched before the confirmation. */
interface PendingDelete {
  backend: SecretBackendResponseModel;
  secrets: SecretListResponseModel[];
}

/**
 * The organization's secret backends, its own and the installation's.
 *
 * A backend declared here is always decentralized: Launchbay records that it
 * exists and never reads it, so there is nothing to configure beyond a name
 * and a type. The name is what a satellite's settings are named after, and what
 * every secret stored here records, which is why neither it nor the type can
 * be edited afterwards.
 */
export default function SecretBackends() {
  const { orgId, slug: orgSlug } = useOrganization();
  const navigate = useNavigate();
  const location = useLocation();

  if (!orgId) {
    return <div className="text-center py-8 text-muted">Invalid organization</div>;
  }

  const viewMode: ViewMode = location.pathname.endsWith('/new') ? 'new' : 'list';
  const basePath = `/orgs/${orgSlug}/secret-backends`;

  const [backends, setBackends] = useState<SecretBackendResponseModel[]>([]);
  const [types, setTypes] = useState<SecretBackendTypeResponseModel[]>([]);
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');
  const [name, setName] = useState('');
  const [type, setType] = useState('');
  const [description, setDescription] = useState('');
  const [pending, setPending] = useState<PendingDelete | null>(null);
  const [expanded, setExpanded] = useState<string>('');

  const selectedType = types.find((available) => available.type === type);

  useEffect(() => {
    loadData();
  }, [orgId, viewMode]);

  const loadData = async () => {
    setLoading(true);
    try {
      if (viewMode === 'list') {
        setBackends(await secretsApi.listSecretBackends({ orgId }));
      } else {
        const available = await secretsApi.listSecretBackendTypes({ orgId });
        setTypes(available);
        setName('');
        setType(available[0]?.type ?? '');
        setDescription('');
        setError('');
      }
    } catch (err) {
      setError('Failed to load secret backends: ' + (err as Error).message);
    } finally {
      setLoading(false);
    }
  };

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setError('');
    try {
      setSubmitting(true);
      await secretsApi.createOrganizationSecretBackend({
        orgId,
        createOrganizationBackendRequestModel: {
          name: name.trim(),
          type,
          description: description.trim() || undefined
        }
      });
      navigate(basePath);
    } catch (err) {
      // The name and prefix collisions are decided by the server, so its own
      // sentence is what explains them; showing it beats restating it here.
      setError(await readApiError(err));
    } finally {
      setSubmitting(false);
    }
  };

  // The warning is the list of secrets recorded as living there. They are not
  // deleted with it: they stop resolving, the way a reference to a deleted
  // secret already does.
  const startDelete = async (backend: SecretBackendResponseModel) => {
    try {
      const secrets = await secretsApi.listSecretBackendSecrets({ orgId, backendId: backend.id });
      setPending({ backend, secrets });
    } catch (err) {
      setError(await readApiError(err));
    }
  };

  const confirmDelete = async () => {
    if (!pending) return;
    try {
      await secretsApi.deleteOrganizationSecretBackend({ orgId, backendId: pending.backend.id });
      setPending(null);
      loadData();
    } catch (err) {
      setPending(null);
      setError(await readApiError(err));
    }
  };

  const { rows, sort } = useSortedRows(backends, ['Name', 'Type', 'Declared by', 'Resolved by'], (backend, column) => {
    if (column === 'Type') return backend.type;
    if (column === 'Declared by') return backend.owned_by_organization ? 'This organization' : 'Installation';
    if (column === 'Resolved by') return resolvedBy(backend);
    return backend.name;
  });

  if (loading) {
    return <div className="text-center py-8 text-muted">Loading...</div>;
  }

  return (
    <div>
      <div className="mb-4">
        <Link
          to={viewMode === 'new' ? basePath : `/orgs/${orgSlug}/settings`}
          className="text-accent-text hover:text-accent-text text-ui font-medium"
        >
          {viewMode === 'new' ? '← Back to Secret Backends' : '← Back to Administration'}
        </Link>
      </div>

      <div className="flex justify-between items-center mb-6">
        <div>
          <h1 className="text-title font-semibold text-ink">
            {viewMode === 'new' ? 'Declare Secret Backend' : 'Secret Backends'}
          </h1>
          <p className="text-muted text-ui mt-1">
            {viewMode === 'new'
              ? 'Launchbay records that the store exists. It never reads it: the satellite running a deploy does.'
              : 'Where this organization’s secrets live. Some are offered by the installation; the rest are your own.'}
          </p>
        </div>
        {viewMode === 'list' && (
          <Button onClick={() => navigate(`${basePath}/new`)}>Declare Backend</Button>
        )}
      </div>

      {error && (
        <Card className="mb-6 border-err-border bg-err-bg">
          <p className="text-ui text-err-text">{error}</p>
        </Card>
      )}

      {viewMode === 'new' && (
        <Card>
          <form onSubmit={handleSubmit} className="space-y-4">
            <Input
              label="Name"
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              placeholder="e.g., team-vault"
            />
            <p className="-mt-2 text-ui text-muted">
              Letters, digits, hyphens and underscores, starting with a letter. The satellite reads this
              backend from settings named after it: <code className="font-mono">team-vault</code>{' '}
              becomes <code className="font-mono">TEAM_VAULT_*</code>. Cannot be changed afterwards,
              because every secret stored here records it.
            </p>
            <Select label="Type" value={type} onChange={(e) => setType(e.target.value)} required>
              {types.map((available) => (
                <option key={available.type} value={available.type}>
                  {available.type}
                </option>
              ))}
            </Select>

            {/* Declaring a backend does nothing to any satellite. This says what
                still has to be done, and it tracks the name as it is typed,
                because the name is what produces the prefix. */}
            {selectedType && (
              <div className="rounded-lg border border-line bg-panel-2 p-4">
                <h3 className="text-ui font-medium text-dim mb-2">
                  What the satellite will need
                </h3>
                <SatelliteSettings
                  settings={resolveSettingNames(selectedType.satellite_settings, name.trim())}
                  provisional={!name.trim()}
                  emptyNote="This kind of backend needs no satellite settings: the satellite reads it from the cluster it already runs in."
                />
              </div>
            )}
            <Input
              label="Description"
              type="text"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Which store this is, and who runs it."
            />
            <div className="flex justify-end gap-2">
              <Button variant="secondary" type="button" onClick={() => navigate(basePath)} disabled={submitting}>
                Cancel
              </Button>
              <Button type="submit" disabled={submitting || !type}>
                {submitting ? 'Declaring...' : 'Declare Backend'}
              </Button>
            </div>
          </form>
        </Card>
      )}

      {viewMode === 'list' && pending && (
        <Card className="mb-6 border-accent-border bg-accent-bg">
          <h2 className="font-semibold text-ink">Delete {pending.backend.name}?</h2>
          {pending.secrets.length > 0 ? (
            <>
              <p className="text-ui text-dim mt-2">
                {pending.secrets.length} secret{pending.secrets.length === 1 ? '' : 's'} recorded as living
                here will stop resolving. The values in the store itself are untouched, and the secrets are
                not deleted.
              </p>
              <ul className="mt-2 list-disc list-inside text-ui font-mono text-dim">
                {pending.secrets.map((secret) => (
                  <li key={secret.id}>{secret.name}</li>
                ))}
              </ul>
            </>
          ) : (
            <p className="text-ui text-dim mt-2">No secrets are recorded as living here.</p>
          )}
          <div className="flex justify-end gap-2 mt-4">
            <Button variant="secondary" onClick={() => setPending(null)}>Cancel</Button>
            <Button
              variant="danger"
              onClick={() => void confirmDelete()}
            >
              Delete Backend
            </Button>
          </div>
        </Card>
      )}

      {viewMode === 'list' && (
        <Card noPadding>
          <Table>
            <Thead>
              <Tr>
                <Th sort={sort} column="Name">Name</Th>
                <Th sort={sort} column="Type">Type</Th>
                <Th sort={sort} column="Declared by">Declared by</Th>
                <Th sort={sort} column="Resolved by">Resolved by</Th>
                <Th align="right">Actions</Th>
              </Tr>
            </Thead>
            <Tbody>
              {rows.map((backend) => (
                <Fragment key={backend.name}>
                  <Tr>
                    <Td className="font-medium text-ink">
                      {backend.name}
                      {/* A backend the registry set aside is listed anyway, with
                          the reason, because deleting it is the only fix and the
                          listing is where that happens. */}
                      {backend.unusable_reason && (
                        <span className="block text-ui-sm font-normal text-accent-text whitespace-normal max-w-md mt-1">
                          Unusable: {backend.unusable_reason}
                        </span>
                      )}
                      {backend.description && !backend.unusable_reason && (
                        <span className="block text-ui-sm font-normal text-muted whitespace-normal max-w-md mt-1">
                          {backend.description}
                        </span>
                      )}
                    </Td>
                    <Td className="text-muted">{backend.type}</Td>
                    <Td className="text-muted">
                      {backend.owned_by_organization ? 'This organization' : 'Installation'}
                    </Td>
                    <Td className="text-muted">{resolvedBy(backend)}</Td>
                    <Td align="right">
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => setExpanded(expanded === backend.name ? '' : backend.name)}
                      >
                        {expanded === backend.name ? 'Hide settings' : 'Satellite settings'}
                      </Button>
                      {/* Only its owner may delete one. An installation backend
                          belongs to the operator's configuration. */}
                      {backend.owned_by_organization && (
                        <Button
                          variant="ghost"
                          size="sm"
                          className="text-err-text hover:bg-err-bg"
                          onClick={() => void startDelete(backend)}
                        >
                          Delete
                        </Button>
                      )}
                    </Td>
                  </Tr>
                  {/* Expanded in place rather than on a page of its own: it is
                      read while setting up a satellite, alongside the others. */}
                  {expanded === backend.name && (
                    <Tr>
                      <Td colSpan={5} className="bg-panel-2 whitespace-normal">
                        <p className="text-ui-sm text-muted mb-2">
                          What a satellite must be equipped with to read{' '}
                          <span className="font-medium text-dim">{backend.name}</span>.
                        </p>
                        <SatelliteSettings settings={backend.satellite_settings} emptyNote={emptyNoteFor(backend)} />
                      </Td>
                    </Tr>
                  )}
                </Fragment>
              ))}
              {rows.length === 0 && (
                <Tr>
                  <Td className="text-center text-muted py-8" colSpan={5} align="center">
                    No secret backends.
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

/**
 * Who reads this backend at deploy time. An unusable one is read by nobody:
 * the secrets pointing at it do not resolve until it is fixed or deleted.
 */
function resolvedBy(backend: SecretBackendResponseModel): string {
    if (backend.unusable_reason) return 'Nobody';
    return backend.centralized ? 'Launchbay' : 'The satellite';
}

/**
 * Why a backend needs no satellite settings. There is always a reason and they are
 * not the same reason: a centralized backend is read by Launchbay itself and
 * a satellite never touches it, while a decentralized one with no settings is
 * read from the environment the satellite already has.
 */
function emptyNoteFor(backend: SecretBackendResponseModel): string {
    if (backend.centralized) {
        return 'Launchbay reads this backend itself, so no satellite needs settings for it.';
    }
    return 'This kind of backend needs no satellite settings: the satellite reads it from the cluster it already runs in.';
}
