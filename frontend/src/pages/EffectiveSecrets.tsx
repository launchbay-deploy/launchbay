import { useEffect, useState } from 'react';
import { useParams, Link } from 'react-router-dom';
import { secretsApi, applicationsApi } from '../api/config';
import { useOrganization } from '../org/OrganizationContext';
import { Card } from '../components/UI/Card';
import { Table, Thead, Tbody, Tr, Th, Td } from '../components/UI/Table';
import type { ApplicationDetailResponseModel } from '../generated/src/models';
import { SecretUses } from '../components/SecretWhereUsed';
import { effectiveSecrets, type EffectiveSecret } from '../app/effectiveSecrets';

// A secret is the same on every deploy target, so what an application
// resolves is one list: each name, the scope it resolves from after
// shadowing, the wider scopes it hides, and where the application uses it.
export default function EffectiveSecrets() {
  const { orgId, slug: orgSlug } = useOrganization();
  const { appGroupId, applicationId } = useParams<{ appGroupId: string; applicationId: string }>();

  const [application, setApplication] = useState<ApplicationDetailResponseModel | null>(null);
  const [secrets, setSecrets] = useState<EffectiveSecret[]>([]);
  const [loading, setLoading] = useState<boolean>(true);
  const [error, setError] = useState<string>('');

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [orgId, appGroupId, applicationId]);

  const load = async (): Promise<void> => {
    if (!orgId || !appGroupId || !applicationId) return;
    setLoading(true);
    try {
      const [app, rows] = await Promise.all([
        applicationsApi.getApplication({ orgId, appGroupId, applicationId }),
        secretsApi.getEffectiveSecrets({ orgId, appGroupId, applicationId }),
      ]);
      setApplication(app);
      setSecrets(effectiveSecrets(rows));
      setError('');
    } catch (err: any) {
      setError(err.message || 'Could not load effective secrets');
    } finally {
      setLoading(false);
    }
  };

  if (loading) {
    return <div className="text-center py-8 text-muted">Loading...</div>;
  }

  const backPath = `/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}/secrets`;

  return (
    <div>
      <Link to={backPath} className="text-ui text-accent-text hover:text-accent-text">
        ← Back to Secrets
      </Link>

      <div className="mt-2 mb-6">
        <h1 className="text-title font-semibold text-ink">Effective Secrets</h1>
        <p className="text-muted mt-1">
          Every secret name {application?.name ?? 'this application'} can reference as{' '}
          <code className="font-mono">{'{{ secrets.NAME }}'}</code> or name in a target variable entry, the scope it
          resolves from, the wider scopes it shadows, and where this application uses it. The same on every deploy
          target. Names and sources only, never values.
        </p>
      </div>

      {error && (
        <Card className="mb-6">
          <p className="text-ui text-err-text">{error}</p>
        </Card>
      )}

      <Card noPadding>
        <Table>
          <Thead>
            <Tr>
              <Th>Name</Th>
              <Th>Resolves from</Th>
              <Th>Stored in</Th>
              <Th>Shadows</Th>
              <Th>Used by</Th>
            </Tr>
          </Thead>
          <Tbody>
            {secrets.map((row) => (
              <Tr key={row.name}>
                <Td className="font-medium text-ink">{row.name}</Td>
                <Td className="text-muted capitalize">{row.scope}</Td>
                <Td className="text-muted">{row.backend}</Td>
                <Td className="text-muted">
                  {row.shadows.length > 0 ? row.shadows.join(', ') : <span className="text-dim">nothing</span>}
                </Td>
                <Td className="text-muted">
                  {row.used ? (
                    <SecretUses targetVariableEntries={row.targetVariableEntries} references={row.references} />
                  ) : (
                    <span className="text-dim">not used</span>
                  )}
                </Td>
              </Tr>
            ))}
            {secrets.length === 0 && (
              <Tr>
                <Td className="text-center text-muted py-8" colSpan={5} align="center">
                  No secret is visible to this application.
                </Td>
              </Tr>
            )}
          </Tbody>
        </Table>
      </Card>
    </div>
  );
}
