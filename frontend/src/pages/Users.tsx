import { useState, useEffect, FormEvent } from 'react';
import { useParams, useNavigate, useLocation, Link } from 'react-router-dom';
import { usersApi } from '../api/config';
import type { UserListResponseModel } from '../generated/src/models';
import { Button } from '../components/UI/Button';
import { Card } from '../components/UI/Card';
import { CopyButton } from '../components/UI/CopyButton';
import { Input } from '../components/UI/Input';
import { Modal } from '../components/UI/Modal';
import { Table, Thead, Tbody, Tr, Th, Td } from '../components/UI/Table';
import { Tag } from '../components/UI/Tag';
import { useOrganization } from '../org/OrganizationContext';
import { useAuth } from '../auth/AuthContext';
import { canAddMembers, signInStatus } from '../app/members';

interface FormData {
  name: string;
  username: string;
  email: string;
}

type ViewMode = 'list' | 'new' | 'edit';

/**
 * The organization's members: the people who can sign in to it.
 *
 * Someone becomes a member by being added with their email. Nothing is sent
 * to them: their first sign-in at the identity provider links them to the
 * member with that email, so the admin tells them where to sign in, and the
 * list shows who has not made it in yet. Removing a member signs them out
 * once their access token runs out.
 */
export default function Users() {
  const { orgId, slug: orgSlug } = useOrganization();
  const { signInMethod } = useAuth();
  const { userId } = useParams<{ userId: string }>();
  const navigate = useNavigate();
  const location = useLocation();

  const getViewMode = (): ViewMode => {
    if (location.pathname.endsWith('/new')) return 'new';
    if (location.pathname.endsWith('/edit')) return 'edit';
    return 'list';
  };
  const viewMode = getViewMode();
  const addingAllowed = canAddMembers(signInMethod);

  const [users, setUsers] = useState<UserListResponseModel[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [formData, setFormData] = useState<FormData>({ name: '', username: '', email: '' });
  const [saving, setSaving] = useState(false);
  const [removing, setRemoving] = useState<UserListResponseModel | null>(null);
  const [removeError, setRemoveError] = useState<string | null>(null);
  const [removeBusy, setRemoveBusy] = useState(false);

  const basePath = `/orgs/${orgSlug}/users`;
  const signInUrl = window.location.origin;

  useEffect(() => {
    if (orgId) loadData();
  }, [orgId, viewMode, userId]);

  if (!orgId) {
    return <div className="text-center py-8 text-muted">Invalid parameters</div>;
  }

  async function loadData() {
    if (!orgId) return;
    setLoading(true);
    setError(null);
    try {
      if (viewMode === 'list') {
        const data = await usersApi.listUsers({ orgId });
        setUsers(data || []);
      } else if (viewMode === 'edit' && userId) {
        const user = await usersApi.getUser({ orgId, userId });
        setFormData({ name: user.name, username: user.username, email: user.email ?? '' });
      } else if (viewMode === 'new') {
        setFormData({ name: '', username: '', email: '' });
      }
    } catch (err) {
      setError('Could not load members: ' + (err as Error).message);
    } finally {
      setLoading(false);
    }
  }

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    try {
      if (viewMode === 'edit' && userId) {
        // An empty email removes it.
        await usersApi.updateUser({
          orgId,
          userId,
          updateUserRequestModel: formData,
        });
      } else {
        await usersApi.createUser({
          orgId,
          createUserRequestModel: { ...formData, email: formData.email || undefined },
        });
      }
      navigate(basePath);
    } catch (err) {
      setError('Could not save the member: ' + (err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  const openRemove = (user: UserListResponseModel) => {
    setRemoveError(null);
    setRemoving(user);
  };

  const confirmRemove = async () => {
    if (!removing) return;
    setRemoveBusy(true);
    setRemoveError(null);
    try {
      await usersApi.deleteUser({ orgId, userId: removing.id });
      setRemoving(null);
      loadData();
    } catch (err) {
      setRemoveError('Could not remove the member: ' + (err as Error).message);
    } finally {
      setRemoveBusy(false);
    }
  };

  if (loading) {
    return <div className="text-center py-8 text-muted">Loading...</div>;
  }

  const isForm = viewMode === 'new' || viewMode === 'edit';

  return (
    <div>
      {isForm && (
        <div className="mb-4">
          <Link to={basePath} className="text-accent-text text-ui font-medium">
            ← Back to Members
          </Link>
        </div>
      )}

      <div className="flex justify-between items-center mb-6">
        <h1 className="text-title font-semibold text-ink">
          {viewMode === 'new' && 'Add member'}
          {viewMode === 'edit' && 'Edit member'}
          {viewMode === 'list' && 'Members'}
        </h1>
        {viewMode === 'list' && addingAllowed && (
          <Button onClick={() => navigate(`${basePath}/new`)}>Add member</Button>
        )}
      </div>

      {error && (
        <div role="alert" className="mb-4 rounded-md border border-err-border bg-err-bg px-4 py-3 text-ui text-err-text">
          {error}
        </div>
      )}

      {!addingAllowed && viewMode !== 'edit' && (
        <p className="mb-4 text-ui text-muted">
          This installation signs in with passwords, which is for development only. Its users come from
          the seeder, so members can be removed here but not added.
        </p>
      )}

      {(viewMode === 'edit' || (viewMode === 'new' && addingAllowed)) && (
        <Card className="mb-6">
          <form onSubmit={handleSubmit} className="space-y-4">
            {viewMode === 'new' && (
              <p className="text-ui text-muted">
                Nothing is sent to them. Their first sign-in at your identity provider with this email
                links them to this member, so let them know to sign in at{' '}
                <span className="font-mono text-ink">{signInUrl}</span>{' '}
                <CopyButton value={signInUrl} label="Copy link" />
              </p>
            )}
            <Input
              label="Email"
              type="email"
              value={formData.email}
              onChange={(e) => setFormData({ ...formData, email: e.target.value })}
              required={viewMode === 'new'}
              placeholder="The email they sign in with"
            />
            <Input
              label="Name"
              type="text"
              value={formData.name}
              onChange={(e) => setFormData({ ...formData, name: e.target.value })}
              required
              placeholder="Full name"
            />
            <Input
              label="Username"
              type="text"
              value={formData.username}
              onChange={(e) => setFormData({ ...formData, username: e.target.value })}
              required
              placeholder="Shown as who deployed"
            />
            <div className="flex justify-end gap-2">
              <Button variant="secondary" type="button" onClick={() => navigate(basePath)}>
                Cancel
              </Button>
              <Button type="submit" disabled={saving}>
                {viewMode === 'edit' ? 'Save' : 'Add member'}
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
                <Th>Username</Th>
                <Th>Email</Th>
                <Th>Signed in</Th>
                <Th align="right">Actions</Th>
              </Tr>
            </Thead>
            <Tbody>
              {users.map((user) => {
                const status = signInStatus(user);
                return (
                  <Tr key={user.id}>
                    <Td className="font-medium text-ink">{user.name}</Td>
                    <Td className="text-muted">{user.username}</Td>
                    <Td className="text-muted">{user.email}</Td>
                    <Td>
                      {status.signedIn ? (
                        <span className="text-ui-sm text-muted">{status.label}</span>
                      ) : (
                        <Tag color="text-info-text">{status.label}</Tag>
                      )}
                    </Td>
                    <Td align="right">
                      <div className="flex justify-end space-x-2">
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() => navigate(`${basePath}/${user.id}/edit`)}
                        >
                          Edit
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          className="text-err-text hover:bg-err-bg"
                          onClick={() => openRemove(user)}
                        >
                          Remove
                        </Button>
                      </div>
                    </Td>
                  </Tr>
                );
              })}
              {users.length === 0 && (
                <Tr>
                  <Td className="text-center text-muted py-8" colSpan={5} align="center">
                    {addingAllowed ? 'No members yet. Add one by their email.' : 'No members.'}
                  </Td>
                </Tr>
              )}
            </Tbody>
          </Table>
        </Card>
      )}

      <Modal
        open={removing !== null}
        onClose={() => setRemoving(null)}
        title="Remove member"
        subtitle={removing ? `${removing.name} (${removing.email ?? removing.username})` : undefined}
        width="max-w-[520px]"
        footer={
          <div className="flex items-center justify-end gap-2">
            <Button variant="secondary" onClick={() => setRemoving(null)}>
              Cancel
            </Button>
            <Button variant="danger" onClick={confirmRemove} isLoading={removeBusy} disabled={removeBusy}>
              Remove
            </Button>
          </div>
        }
      >
        <div className="space-y-3 text-ui text-dim">
          <p>
            They can no longer sign in, and they are signed out once their current session token runs
            out. Their role assignments and settings go with them.
          </p>
          <p>
            Deploys and rollouts they started stay in the history, but no longer name them: they show as
            started with an API key. API keys they created belong to the organization and keep working.
          </p>
          {removeError && (
            <p role="alert" className="text-err-text">
              {removeError}
            </p>
          )}
        </div>
      </Modal>
    </div>
  );
}
