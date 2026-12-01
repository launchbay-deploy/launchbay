import { useState, useEffect } from 'react';
import { useParams, Link } from 'react-router-dom';
import { satellitesApi } from '../api/config';
import type { SatelliteJobListResponseModel } from '../generated/src/models';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDateTime } from '../utils/datetime';
import { useOrganization } from '../org/OrganizationContext';

export default function SatelliteJobs() {
  const { orgId, slug: orgSlug } = useOrganization();
  const { satelliteId } = useParams<{ satelliteId: string }>();
  const [jobs, setJobs] = useState<SatelliteJobListResponseModel[]>([]);
  const [loading, setLoading] = useState(true);
  const [satelliteName, setSatelliteName] = useState<string>('');

  useEffect(() => {
    loadJobs();
    // Get satellite name from URL query params if available
    const params = new URLSearchParams(window.location.search);
    const name = params.get('name');
    if (name) {
      setSatelliteName(name);
    }
  }, [orgId, satelliteId]);

  const loadJobs = async () => {
    if (!orgId || !satelliteId) return;
    try {
      const data = await satellitesApi.listSatelliteJobs({
        organizationId: orgId,
        satelliteId
      });
      setJobs(data || []);
    } catch (error) {
      alert('Failed to load satellite jobs: ' + (error as Error).message);
    } finally {
      setLoading(false);
    }
  };

  const { settings } = useUserSettings();
  const fmtDate = (date?: Date) => formatDateTime(date, settings);

  const getStatusColor = (status: string) => {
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

  const calculateDuration = (started?: Date, completed?: Date) => {
    if (!started) return '-';
    const end = completed || new Date();
    const duration = Math.round((end.getTime() - new Date(started).getTime()) / 1000);
    if (duration < 60) return `${duration}s`;
    if (duration < 3600) return `${Math.round(duration / 60)}m`;
    return `${Math.round(duration / 3600)}h`;
  };

  if (loading) {
    return <div className="text-center py-8">Loading...</div>;
  }

  return (
    <div>
      {/* Breadcrumb */}
      <div className="mb-4">
        <Link
          to={`/orgs/${orgSlug}/satellites`}
          className="text-info-text hover:text-info-text text-ui"
        >
          ← Back to Satellites
        </Link>
      </div>

      {/* Header */}
      <div className="flex justify-between items-center mb-6">
        <div>
          <h1 className="text-title font-semibold text-ink">Satellite Jobs</h1>
          <p className="text-dim mt-1 text-ui">
            {satelliteName && <span className="font-medium">{satelliteName}</span>}
            {satelliteName && ' • '}
            <span className="font-mono text-ui-sm">{satelliteId}</span>
          </p>
        </div>
        <button
          onClick={loadJobs}
          className="h-[30px] inline-flex items-center rounded-ui-lg bg-accent px-3 text-ui font-semibold text-accent-ink hover:brightness-105"
        >
          Refresh
        </button>
      </div>

      {jobs.length === 0 ? (
        <div className="bg-panel shadow rounded-lg p-8 text-center text-muted">
          No jobs found for this satellite.
        </div>
      ) : (
        <div className="bg-panel shadow rounded-lg overflow-hidden">
          <table className="min-w-full divide-y divide-line">
            <thead className="bg-panel-2">
              <tr>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Job ID</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Status</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Type</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Deploy</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Step ID</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Assigned</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Started</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Completed</th>
                <th className="px-6 py-3 text-left text-ui-sm font-medium text-muted uppercase">Duration</th>
              </tr>
            </thead>
            <tbody className="bg-panel divide-y divide-line">
              {jobs.map((job) => (
                <tr key={job.id} className="hover:bg-panel-2">
                  <td className="px-6 py-4 whitespace-nowrap">
                    <div className="text-ui font-mono text-ink">{job.id.substring(0, 8)}...</div>
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap">
                    <span className={`px-2 py-1 text-ui-sm rounded ${getStatusColor(job.status)}`}>
                      {job.status}
                    </span>
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap">
                    <span className="px-2 py-1 text-ui-sm bg-info-bg text-info-text rounded">
                      {job.job_type}
                    </span>
                  </td>
                  <td className="px-6 py-4">
                    <div className="text-ui font-mono text-ink">{job.deploy_id.substring(0, 8)}...</div>
                  </td>
                  <td className="px-6 py-4">
                    <div className="text-ui font-mono text-muted">{job.step_id.substring(0, 8)}...</div>
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap">
                    <div className="text-ui text-ink">{fmtDate(job.assigned_at)}</div>
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap">
                    <div className="text-ui text-ink">{fmtDate(job.started_at)}</div>
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap">
                    <div className="text-ui text-ink">{fmtDate(job.completed_at)}</div>
                  </td>
                  <td className="px-6 py-4 whitespace-nowrap">
                    <div className="text-ui text-dim">
                      {calculateDuration(job.started_at, job.completed_at)}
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
