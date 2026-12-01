import { useEffect, useRef, useState, FormEvent } from 'react';
import { useParams, useNavigate, useLocation, Link } from 'react-router-dom';
import { secretsApi, applicationsApi } from '../api/config';
import { useOrganization } from '../org/OrganizationContext';
import { readApiError } from '../utils/apiError';
import { SCOPE_LABELS, type Scope } from '../lib/secrets';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDateTime } from '../utils/datetime';
import { Card } from '../components/UI/Card';
import { Button } from '../components/UI/Button';
import { CopyButton } from '../components/UI/CopyButton';
import { Input } from '../components/UI/Input';
import { Table, Thead, Tbody, Tr, Th, Td } from '../components/UI/Table';
import { Select } from '../components/UI/Select';
import { useScrollLock } from '../hooks/useScrollLock';
import { whereUsed, type WhereUsed } from '../app/effectiveSecrets';
import { SecretWhereUsed } from '../components/SecretWhereUsed';
import type {
  SecretListResponseModel,
  SecretBackendResponseModel,
  ApplicationDetailResponseModel,
  CreateSecretRequestModel,
  UpdateSecretRequestModel,
  SecretReferencedByResponseModel,
} from '../generated/src/models';

// DeleteRequest is a pending deletion: the secret, where it is used once the
// lookup returns, and anything that went wrong looking or deleting.
type DeleteRequest = {
  secret: SecretListResponseModel;
  usage: WhereUsed | null;
  error: string | null;
  working: boolean;
};

export default function Secrets() {
  const { appGroupId, applicationId, secretId } = useParams<{
    appGroupId: string;
    applicationId: string;
    secretId: string;
  }>();

  // The same page serves all three scopes; which one is decided by how much of
  // the path is present.
  const scope: Scope = applicationId
    ? 'application'
    : appGroupId
      ? 'application_group'
      : 'organization';
  const { orgId, slug: orgSlug } = useOrganization();
  const { settings } = useUserSettings();
  const navigate = useNavigate();
  const location = useLocation();

  const getViewMode = (): 'list' | 'new' | 'edit' => {
    if (location.pathname.endsWith('/new')) return 'new';
    if (location.pathname.endsWith('/edit')) return 'edit';
    return 'list';
  };
  const viewMode = getViewMode();

  const [loading, setLoading] = useState<boolean>(true);
  const [submitting, setSubmitting] = useState<boolean>(false);
  const [secrets, setSecrets] = useState<SecretListResponseModel[]>([]);
  const [application, setApplication] = useState<ApplicationDetailResponseModel | null>(null);
  const [backends, setBackends] = useState<SecretBackendResponseModel[]>([]);
  const [formError, setFormError] = useState<string>('');
  // The delete dialog. usage is null while the lookup is in flight, so the
  // dialog can say it is still checking rather than claim nothing uses it.
  const [deleting, setDeleting] = useState<DeleteRequest | null>(null);
  useScrollLock(deleting !== null);

  const [name, setName] = useState<string>('');
  const [description, setDescription] = useState<string>('');
  const [value, setValue] = useState<string>('');
  const [backendName, setBackendName] = useState<string>('');
  const [backendKey, setBackendKey] = useState<string>('');
  // The path the secret arrived with, so an untouched field is not sent back
  // and put through its checks again on every description edit.
  const [storedPath, setStoredPath] = useState<string>('');
  const [managedSecret, setManagedSecret] = useState<boolean>(true);
  // Where the secret being edited is used; null while unknown.
  const [editUsage, setEditUsage] = useState<WhereUsed | null>(null);
  const currentSecretId = useRef(secretId);
  currentSecretId.current = secretId;

  const basePath =
    scope === 'application'
      ? `/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}/secrets`
      : scope === 'application_group'
        ? `/orgs/${orgSlug}/application-groups/${appGroupId}/secrets`
        : `/orgs/${orgSlug}/secrets`;
  // Back the way you came in. Every scope's secrets are linked from that
  // scope's own page: an application's from its detail page, a group's from the
  // page listing its applications, the organization's from the page listing its
  // groups. See frontend/CONTEXT.md.
  const parentPath =
    scope === 'application'
      ? `/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}`
      : scope === 'application_group'
        ? `/orgs/${orgSlug}/application-groups/${appGroupId}/applications`
        : `/orgs/${orgSlug}/application-groups`;
  const parentLabel =
    scope === 'application' ? 'Application' : scope === 'application_group' ? 'Applications' : 'App Groups';

  // The generated client has one operation per scope rather than one taking a
  // scope, so the page picks the right one rather than building paths itself.
  const listForScope = (org: string) => {
    if (scope === 'application') {
      return secretsApi.listSecrets({ orgId: org, appGroupId: appGroupId!, applicationId: applicationId! });
    }
    if (scope === 'application_group') {
      return secretsApi.listApplicationGroupSecrets({ orgId: org, appGroupId: appGroupId! });
    }
    return secretsApi.listOrganizationSecrets({ orgId: org });
  };

  const getForScope = (org: string, id: string) => {
    if (scope === 'application') {
      return secretsApi.getSecret({ orgId: org, appGroupId: appGroupId!, applicationId: applicationId!, secretId: id });
    }
    if (scope === 'application_group') {
      return secretsApi.getApplicationGroupSecret({ orgId: org, appGroupId: appGroupId!, secretId: id });
    }
    return secretsApi.getOrganizationSecret({ orgId: org, secretId: id });
  };

  const createForScope = (org: string, body: CreateSecretRequestModel) => {
    if (scope === 'application') {
      return secretsApi.createSecret({
        orgId: org, appGroupId: appGroupId!, applicationId: applicationId!,
        createSecretRequestModel: body,
      });
    }
    if (scope === 'application_group') {
      return secretsApi.createApplicationGroupSecret({
        orgId: org, appGroupId: appGroupId!, createSecretRequestModel: body,
      });
    }
    return secretsApi.createOrganizationSecret({ orgId: org, createSecretRequestModel: body });
  };

  const updateForScope = (org: string, id: string, body: UpdateSecretRequestModel) => {
    if (scope === 'application') {
      return secretsApi.updateSecret({
        orgId: org, appGroupId: appGroupId!, applicationId: applicationId!, secretId: id,
        updateSecretRequestModel: body,
      });
    }
    if (scope === 'application_group') {
      return secretsApi.updateApplicationGroupSecret({
        orgId: org, appGroupId: appGroupId!, secretId: id, updateSecretRequestModel: body,
      });
    }
    return secretsApi.updateOrganizationSecret({ orgId: org, secretId: id, updateSecretRequestModel: body });
  };

  const referencesForScope = (org: string, id: string): Promise<SecretReferencedByResponseModel[]> => {
    if (scope === 'application') {
      return secretsApi.listSecretReferences({ orgId: org, appGroupId: appGroupId!, applicationId: applicationId!, secretId: id });
    }
    if (scope === 'application_group') {
      return secretsApi.listApplicationGroupSecretReferences({ orgId: org, appGroupId: appGroupId!, secretId: id });
    }
    return secretsApi.listOrganizationSecretReferences({ orgId: org, secretId: id });
  };

  const deleteForScope = (org: string, id: string) => {
    if (scope === 'application') {
      return secretsApi.deleteSecret({ orgId: org, appGroupId: appGroupId!, applicationId: applicationId!, secretId: id });
    }
    if (scope === 'application_group') {
      return secretsApi.deleteApplicationGroupSecret({ orgId: org, appGroupId: appGroupId!, secretId: id });
    }
    return secretsApi.deleteOrganizationSecret({ orgId: org, secretId: id });
  };

  useEffect(() => {
    loadData();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [orgId, appGroupId, applicationId, viewMode, secretId]);

  const loadData = async (): Promise<void> => {
    if (!orgId) return;
    setLoading(true);
    try {
      if (applicationId && appGroupId) {
        setApplication(await applicationsApi.getApplication({ orgId, appGroupId, applicationId }));
      } else {
        setApplication(null);
      }

      const available = await secretsApi.listSecretBackends({ orgId });
      setBackends(available);

      if (viewMode === 'list') {
        const rows = await listForScope(orgId);
        setSecrets(rows);
      } else if (viewMode === 'edit' && secretId) {
        const secret = await getForScope(orgId, secretId);
        setName(secret.name);
        setDescription(secret.description);
        setValue('');
        setBackendName(secret.backend);
        setBackendKey(secret.backend_key);
        setStoredPath(secret.backend_key);
        setManagedSecret(secret.managed);
        // Where it is used is shown alongside, and a failure to look it up
        // must not stop the secret being edited.
        setEditUsage(null);
        const requested = secretId;
        referencesForScope(orgId, secretId)
          .then((rows) => {
            // A late answer for a secret no longer on screen is dropped.
            if (currentSecretId.current === requested) setEditUsage(whereUsed(rows));
          })
          .catch(() => undefined);
      } else {
        setEditUsage(null);
        setName('');
        setDescription('');
        setValue('');
        setBackendName(available[0]?.name ?? '');
        setBackendKey('');
        setStoredPath('');
        setManagedSecret(true);
      }
    } catch (error: any) {
      alert('Failed to load data: ' + error.message);
    } finally {
      setLoading(false);
    }
  };

  const selectedBackend = backends.find((backend) => backend.name === backendName);

  const handleSubmit = async (e: FormEvent<HTMLFormElement>): Promise<void> => {
    e.preventDefault();
    if (!orgId) return;
    setFormError('');
    setSubmitting(true);

    try {
      if (viewMode === 'edit' && secretId) {
        await updateForScope(orgId, secretId, {
          description,
          // An untouched value field leaves the stored value alone, and a
          // registered secret's value is not Launchbay's to replace.
          ...(value && managedSecret ? { value } : {}),
          // Repointing a registered secret. An unchanged path is left out
          // rather than sent back, so saving a description does not put the
          // path through its checks again.
          ...(!managedSecret && backendKey !== storedPath ? { backend_key: backendKey } : {}),
        });
      } else {
        await createForScope(orgId, {
          name,
          description,
          backend: backendName,
          // A backend Launchbay can write to takes a value; anywhere else,
          // the value is already there and we only record where.
          ...(selectedBackend?.can_create ? { value } : { backend_key: backendKey }),
        });
      }
      navigate(basePath);
    } catch (error: any) {
      setFormError(await readApiError(error));
    } finally {
      setSubmitting(false);
    }
  };

  // Deleting asks first, and the question is answered with where the secret
  // is used. Nothing here blocks the deletion: a narrower secret may be
  // deleted on purpose so a wider one takes over, and the list is there so the
  // decision is an informed one.
  const handleDelete = async (secret: SecretListResponseModel): Promise<void> => {
    if (!orgId) return;
    setDeleting({ secret, usage: null, error: null, working: false });
    try {
      const usage = whereUsed(await referencesForScope(orgId, secret.id));
      setDeleting((current) => (current?.secret.id === secret.id ? { ...current, usage } : current));
    } catch (error: any) {
      // usage stays null: the one case where the user must not be
      // reassured is the case where the check itself failed.
      const message = await readApiError(error);
      setDeleting((current) =>
        current?.secret.id === secret.id ? { ...current, error: message } : current
      );
    }
  };

  const confirmDelete = async (): Promise<void> => {
    if (!orgId || !deleting) return;
    setDeleting({ ...deleting, working: true });
    try {
      await deleteForScope(orgId, deleting.secret.id);
      setDeleting(null);
      loadData();
    } catch (error: any) {
      setDeleting({ ...deleting, working: false, error: await readApiError(error) });
    }
  };

  if (loading) {
    return <div className="text-center py-8 text-muted">Loading...</div>;
  }

  if (viewMode === 'new' || viewMode === 'edit') {
    const editing = viewMode === 'edit';

    // The path is the one field that says *where*. A registered secret's is a
    // pointer and correcting it is cheap, because nothing moves; a managed one's
    // is derived by Launchbay, which also wrote the value there, so it is shown
    // rather than hidden but cannot be changed.
    const pathReadOnly = editing && managedSecret;
    const pathField = (
      <Input
        label="Path"
        type="text"
        value={backendKey}
        onChange={(e) => setBackendKey(e.target.value)}
        required={!pathReadOnly}
        disabled={pathReadOnly}
        placeholder={editing ? '' : 'Where the value already lives in this backend'}
      />
    );

    // Whether a mistake surfaces now or at deploy time.
    const checkedNote = selectedBackend?.can_verify
      ? 'The path is checked before the secret is saved.'
      : 'The path cannot be checked from here, so this is taken on trust: a mistake will only surface when a deploy tries to resolve it.';

    return (
      <div>
        <div className="mb-6">
          <Link to={basePath} className="text-accent-text hover:text-accent-text text-ui font-medium">
            ← Back to Secrets
          </Link>
          <h1 className="text-title font-semibold text-ink mt-2">
            {editing ? `Edit ${name}` : 'New Secret'}
          </h1>
          <p className="text-muted">
            {application?.name ?? `Owned by this ${SCOPE_LABELS[scope]}`}
          </p>
          <p className="text-ui text-muted mt-1">
            A secret is the same on every deploy target. To use a different secret per target, give a target
            variable secret entries instead.
          </p>
        </div>

        <Card className="mb-6">
          <form onSubmit={handleSubmit} className="space-y-4">
            {formError && (
              <div className="rounded-md border border-err-border bg-err-bg px-3 py-2 text-ui text-err-text">
                {formError}
              </div>
            )}

            <Input
              label="Name"
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value.toUpperCase())}
              required
              disabled={editing}
              placeholder="DB_PASSWORD"
            />
            {/* While creating, the hint teaches the syntax and follows what you
                type. While editing, the name is fixed and what you want is the
                reference itself, to paste into a step sequence. The glossary
                calls it a reference; see backend/CONTEXT.md. */}
            {!editing ? (
              <p className="-mt-2 text-ui text-muted">
                Uppercase letters, digits and underscores. Reference it from a step sequence as{' '}
                <code>{`{{ secrets.${name || 'DB_PASSWORD'} }}`}</code>.
              </p>
            ) : (
              <div className="-mt-2">
                <p className="text-ui text-muted mb-1">Reference it from a step sequence as</p>
                <div className="flex items-center gap-2">
                  {/* Selectable, so it can still be copied by hand wherever the
                      clipboard is unavailable. */}
                  <code className="flex-1 select-all rounded bg-chip px-3 py-2 font-mono text-ui text-ink">
                    {`{{ secrets.${name} }}`}
                  </code>
                  <CopyButton value={`{{ secrets.${name} }}`} className="px-3 py-2 text-ui" />
                </div>
              </div>
            )}

            <Input
              label="Description"
              type="text"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="What this is for. Never the value itself."
            />

            {!editing && backends.length > 1 && (
              <Select
                label="Backend"
                value={backendName}
                onChange={(e) => setBackendName(e.target.value)}
              >
                {backends.map((backend) => (
                  <option key={backend.name} value={backend.name}>
                    {backend.name} ({backend.type})
                  </option>
                ))}
              </Select>
            )}

            {editing || selectedBackend?.can_create ? (
              <>
                <Input
                  label={editing ? 'New value' : 'Value'}
                  type="password"
                  value={value}
                  onChange={(e) => setValue(e.target.value)}
                  required={!editing}
                  autoComplete="new-password"
                  placeholder={editing ? 'Leave empty to keep the current value' : ''}
                  disabled={editing && !managedSecret}
                />
                <p className="-mt-2 text-ui text-muted">
                  {editing && !managedSecret
                    ? `This secret points at a path in ${backendName}, which Launchbay does not own. Change the value there.`
                    : 'Stored encrypted. It cannot be viewed again after saving, only replaced.'}
                </p>
              </>
            ) : (
              <>
                {pathField}
                <p className="-mt-2 text-ui text-muted">
                  {selectedBackend?.centralized === false
                    ? `${backendName} is read by the satellite running the deploy, not by Launchbay, so the value never reaches Launchbay.`
                    : `${backendName} does not accept values written by Launchbay.`}{' '}
                  {checkedNote}
                </p>
              </>
            )}

            {/* The path is the one field that says *where*. A registered
                secret's is a pointer and correcting it is cheap, because
                nothing moves; a managed one's is derived by Launchbay, which
                also wrote the value there, so it is shown rather than hidden
                but cannot be changed. */}
            {editing && (
              <>
                {pathField}
                <p className="-mt-2 text-ui text-muted">
                  {managedSecret
                    ? `Launchbay derived this path from the secret's scope and name and wrote the value there, so it cannot be moved.`
                    : `Where the value lives in ${backendName}. Changing it repoints the secret: nothing is copied and nothing is written to the store. ${checkedNote}`}
                </p>
              </>
            )}

            <div className="flex justify-end gap-2">
              <Button
                variant="secondary"
                type="button"
                onClick={() => navigate(basePath)}
                disabled={submitting}
              >
                Cancel
              </Button>
              <Button type="submit" disabled={submitting}>
                {submitting ? 'Saving...' : editing ? 'Save' : 'Create'}
              </Button>
            </div>
          </form>
        </Card>

        {editing && editUsage && (
          <Card className="mb-6">
            <h2 className="text-ui-lg font-semibold text-ink mb-2">Where used</h2>
            <SecretWhereUsed usage={editUsage} />
          </Card>
        )}
      </div>
    );
  }

  return (
    <div>
      {/* An application's secrets are a tab, so the application header and the
          tab bar already say where this is. The organization's and a group's
          are standalone pages and still need naming. */}
      <div className="mb-4">
        {scope !== 'application' && (
          <Link to={parentPath} className="text-accent-text hover:brightness-110 text-ui font-medium">
            ← Back to {parentLabel}
          </Link>
        )}
        <div className="mt-2 flex items-center justify-between">
          <div>
            {scope !== 'application' && <h1 className="text-title font-semibold text-ink">Secrets</h1>}
            <p className="text-muted">
              {application?.name ?? `Owned by this ${SCOPE_LABELS[scope]}`}
              {scope !== 'application' &&
                `. Every application below inherits these unless it defines the same name.`}
            </p>
          </div>
          <Button onClick={() => navigate(`${basePath}/new`)}>New Secret</Button>
        </div>
      </div>

      <Card noPadding>
        <Table>
          <Thead>
            <Tr>
              <Th>Name</Th>
              <Th>Stored in</Th>
              <Th>Description</Th>
              <Th>Last changed</Th>
              <Th align="right">Actions</Th>
            </Tr>
          </Thead>
          <Tbody>
            {secrets.map((secret) => (
              <Tr key={secret.id}>
                <Td className="font-medium text-ink">{secret.name}</Td>
                <Td className="text-muted">
                  {secret.backend}
                  {!secret.managed && (
                    <span
                      className="ml-2 rounded bg-chip px-1.5 py-0.5 text-ui-sm text-dim"
                      title={
                        secret.verified
                          ? 'Points at a path that already held a value in this backend'
                          : 'Points at a path that could not be checked from here'
                      }
                    >
                      {secret.verified ? 'registered' : 'unverified'}
                    </span>
                  )}
                </Td>
                <Td className="text-muted">{secret.description}</Td>
                <Td className="text-muted">
                  {formatDateTime(secret.updated_at, settings)}
                  {secret.updated_by ? ` by ${secret.updated_by}` : ''}
                </Td>
                <Td align="right">
                  <div className="flex justify-end space-x-2">
                    <Button
                      variant="secondary"
                      size="sm"
                      onClick={() => navigate(`${basePath}/${secret.id}/edit`)}
                    >
                      Edit
                    </Button>
                    <Button
                      variant="danger"
                      size="sm"
                      onClick={() => handleDelete(secret)}
                    >
                      Delete
                    </Button>
                  </div>
                </Td>
              </Tr>
            ))}
            {secrets.length === 0 && (
              <Tr>
                <Td className="text-center text-muted py-8" colSpan={5} align="center">
                  No secrets owned by this {SCOPE_LABELS[scope]} yet.
                  {scope === 'application' && ' Inherited secrets are shown below.'}
                </Td>
              </Tr>
            )}
          </Tbody>
        </Table>
      </Card>

      {scope === 'application' && (
        <div className="mt-8">
          <Card>
            <div className="flex items-center justify-between gap-4">
              <div>
                <h2 className="text-ui-lg font-semibold text-ink">Effective secrets</h2>
                <p className="text-ui text-muted mt-1">
                  Which secret each name resolves to for this application, after its own secrets shadow the
                  group's and the organization's.
                </p>
              </div>
              <Button variant="secondary" onClick={() => navigate(`${basePath.replace(/\/secrets$/, '')}/effective-secrets`)}>
                View
              </Button>
            </div>
          </Card>
        </div>
      )}
      {deleting && (
        <div className="fixed inset-0 z-50 overflow-y-auto">
          <div className="flex min-h-full items-center justify-center p-4">
            <div
              className="fixed inset-0 bg-muted bg-opacity-75 transition-opacity"
              onClick={() => !deleting.working && setDeleting(null)}
            />
            <div className="relative bg-panel rounded-lg shadow-xl max-w-lg w-full p-6">
              <h3 className="text-ui-lg font-semibold text-ink mb-2">
                Delete {deleting.secret.name}?
              </h3>

              {deleting.usage === null && deleting.error ? (
                <p className="text-ui text-dim mb-4">
                  Launchbay could not check where this secret is used. Deleting is still possible, but you are
                  doing it without that list.
                </p>
              ) : deleting.usage === null ? (
                <p className="text-ui text-muted mb-4">Checking where it is used...</p>
              ) : (
                <div className="mb-4">
                  <SecretWhereUsed usage={deleting.usage} />
                  {deleting.usage.applications.length > 0 && (
                    <p className="text-ui-sm text-dim mt-2">
                      Deleting it is allowed. Where a secret of the same name at a wider scope is visible, that one
                      takes over; where none is, a deploy that needs this name is refused when it is created.
                    </p>
                  )}
                </div>
              )}

              {deleting.error && (
                <div className="mb-4 rounded-md bg-err-bg border border-err-border px-3 py-2 text-ui text-err-text whitespace-pre-wrap">
                  {deleting.error}
                </div>
              )}

              <div className="flex justify-end gap-3">
                <Button variant="ghost" onClick={() => setDeleting(null)} disabled={deleting.working}>
                  Cancel
                </Button>
                <Button
                  variant="danger"
                  onClick={confirmDelete}
                  disabled={deleting.working}
                >
                  {deleting.working ? 'Deleting...' : 'Delete'}
                </Button>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
