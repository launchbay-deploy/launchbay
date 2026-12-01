import { useState, useEffect } from 'react';
import { useParams, Link } from 'react-router-dom';
import { agentsApi } from '../api/config';
import type { AgentListResponseModel } from '../generated/src/models';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDateTime } from '../utils/datetime';
import { useOrganization } from '../org/OrganizationContext';

export default function Agents() {
  const { orgId, slug: orgSlug } = useOrganization();
  
  const [agents, setAgents] = useState<AgentListResponseModel[]>([]);
  const [loading, setLoading] = useState(true);
  const [includeInactive, setIncludeInactive] = useState(false);

  useEffect(() => {
    loadAgents();
  }, [orgId, includeInactive]);

  const loadAgents = async () => {
    if (!orgId) return;
    try {
      const data = await agentsApi.listAgents({
        organizationId: orgId,
        includeInactive
      });
      setAgents(data || []);
    } catch (error) {
      alert('Failed to load agents: ' + (error as Error).message);
    } finally {
      setLoading(false);
    }
  };

  const { settings } = useUserSettings();
  const fmtDate = (date?: Date) => formatDateTime(date, settings);

  const getStatusColor = (isActive: boolean) => {
    return isActive
      ? 'bg-ok-bg text-ok-text'
      : 'bg-chip text-ink';
  };

  const getJobStatusColor = (status: string) => {
    switch (status) {
      case 'running':
        return 'bg-info-bg text-info-text';
      case 'completed':
        return 'bg-ok-bg text-ok-text';
      case 'failed':
        return 'bg-err-bg text-err-text';
      case 'pending':
        return 'bg-accent-bg text-accent-text';
      default:
        return 'bg-chip text-ink';
    }
  };

  if (loading) {
    return <div className="text-center py-8">Loading...</div>;
  }

  return (
    <div>
      <div className="flex justify-between items-center mb-6">
        <h1 className="text-title font-semibold text-ink">Agents</h1>
        <div className="flex items-center gap-3">
          <label className="flex items-center gap-2 text-ui text-dim">
            <input
              type="checkbox"
              checked={includeInactive}
              onChange={(e) => setIncludeInactive(e.target.checked)}
              className="rounded border-line"
            />
            Show inactive agents
          </label>
          <button
            onClick={loadAgents}
            className="h-[30px] inline-flex items-center rounded-ui-lg bg-accent px-3 text-ui font-semibold text-accent-ink hover:brightness-105"
          >
            Refresh
          </button>
        </div>
      </div>

      {agents.length === 0 ? (
        <div className="bg-panel shadow rounded-lg p-8 text-center text-muted">
          No agents found. {!includeInactive && 'Try enabling "Show inactive agents".'}
        </div>
      ) : (
        <div className="bg-panel shadow rounded-lg overflow-hidden">
          <table className="min-w-full divide-y divide-line">
            <thead className="bg-panel-2">
              <tr>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Name</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Status</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Capabilities</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Targets</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Current Job</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Last Seen</th>
              </tr>
            </thead>
            <tbody className="bg-panel divide-y divide-line">
              {agents.map((agent) => (
                <tr key={agent.id} className="hover:bg-panel-2">
                  <td className="px-6 py-4">
                    <Link
                      to={`/orgs/${orgSlug}/agents/${agent.id}/jobs?name=${encodeURIComponent(agent.name)}`}
                      className="block hover:text-info-text"
                    >
                      <div className="font-medium text-ink hover:text-info-text">{agent.name}</div>
                      <div className="text-ui-sm text-muted font-mono">{agent.id}</div>
                    </Link>
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap">
                    <span className={`px-2 py-1 text-ui-sm rounded ${getStatusColor(agent.is_active)}`}>
                      {agent.is_active ? 'Active' : 'Inactive'}
                    </span>
                  </td>
                  <td className="px-6 py-4">
                    <div className="flex flex-wrap gap-1">
                      {agent.capabilities && agent.capabilities.length > 0 ? (
                        agent.capabilities.map((cap, idx) => (
                          <span
                            key={idx}
                            className="px-2 py-1 text-ui-sm bg-info-bg text-info-text rounded"
                          >
                            {cap}
                          </span>
                        ))
                      ) : (
                        <span className="text-ui text-faint">None</span>
                      )}
                    </div>
                  </td>
                  <td className="px-6 py-4">
                    {agent.targets && Object.keys(agent.targets).length > 0 ? (
                      <div className="flex flex-wrap gap-1">
                        {Object.entries(agent.targets).map(([key, values]) => (
                          <span
                            key={key}
                            className="px-2 py-1 text-ui-sm bg-chip text-purple rounded"
                          >
                            {key}: {values?.join(', ') || 'null'}
                          </span>
                        ))}
                      </div>
                    ) : (
                      <span className="text-ui text-faint">None</span>
                    )}
                  </td>
                  <td className="px-6 py-4">
                    {agent.current_job ? (
                      <div className="text-ui">
                        <div className="flex items-center gap-2">
                          <span className={`px-2 py-1 text-ui-sm rounded ${getJobStatusColor(agent.current_job.status)}`}>
                            {agent.current_job.status}
                          </span>
                          <span className="text-dim">{agent.current_job.job_type}</span>
                        </div>
                        <div className="text-ui-sm text-muted mt-1">
                          Deploy: {agent.current_job.deploy_id.substring(0, 8)}...
                        </div>
                        <div className="text-ui-sm text-muted">
                          Started: {fmtDate(agent.current_job.started_at)}
                        </div>
                      </div>
                    ) : (
                      <span className="text-ui text-faint">No active job</span>
                    )}
                  </td>
                  <td className="px-6 py-4">
                    <div className="text-ui">
                      <div className="text-ink">{fmtDate(agent.last_seen)}</div>
                      {agent.first_seen && (
                        <div className="text-ui-sm text-muted">
                          First seen: {fmtDate(agent.first_seen)}
                        </div>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
