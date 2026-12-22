import { useState, useEffect, useRef } from 'react';
import { useParams, Link, useNavigate } from 'react-router-dom';
import { applicationsApi, versionsApi, deploysApi } from '../api/config';
import type { ApplicationDetailResponseModel, VersionListResponseModel, DeployListResponseModel } from '../generated/src/models';
import { useApplication } from '../app/ApplicationContext';
import { applicationHolds } from '../app/deployTargets';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDateTime } from '../utils/datetime';
import { useOrganization } from '../org/OrganizationContext';
import { DeploysTable } from '../app/DeploysTable';

const RECENT_VERSION_COUNT = 5;

export default function Deploys() {
  const { orgId, slug: orgSlug } = useOrganization();
  const { appGroupId, applicationId, versionId } = useParams<{ appGroupId: string; applicationId: string; versionId?: string }>();
  const navigate = useNavigate();

  if (!orgId || !appGroupId || !applicationId) {
    return <div className="text-center py-8">Invalid parameters</div>;
  }

  const { settings } = useUserSettings();
  const [application, setApplication] = useState<ApplicationDetailResponseModel | null>(null);
  // Deploy targets are drawn in their dimension's colours here as they are
  // everywhere else, so a target reads the same on this page as on the overview.
  // The colours come from the application context, which has already read the
  // dimension group for every tab.
  const { colorOf } = useApplication();
  const basePath = `/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}`;
  const [recentVersions, setRecentVersions] = useState<VersionListResponseModel[]>([]);
  const [selectedVersion, setSelectedVersion] = useState<VersionListResponseModel | null>(null);
  const [deploys, setDeploys] = useState<DeployListResponseModel[]>([]);
  const [loading, setLoading] = useState<boolean>(true);

  // Version search state
  const [versionQuery, setVersionQuery] = useState('');
  const [versionSearchResults, setVersionSearchResults] = useState<VersionListResponseModel[] | null>(null);
  const [searchingVersions, setSearchingVersions] = useState(false);
  const debounceRef = useRef<NodeJS.Timeout | null>(null);

  useEffect(() => {
    loadData();
  }, [orgId, appGroupId, applicationId, versionId]);

  useEffect(() => {
    return () => {
      if (debounceRef.current) {
        clearTimeout(debounceRef.current);
      }
    };
  }, []);

  const loadData = async (): Promise<void> => {
    try {
      const [app, versionResponse] = await Promise.all([
        applicationsApi.getApplication({ orgId, appGroupId, applicationId }),
        versionsApi.listVersions({ orgId, appGroupId, applicationId, limit: RECENT_VERSION_COUNT }),
      ]);
      setApplication(app);
      setRecentVersions(versionResponse.data || []);

      // If versionId is in the URL, find that version and filter deploys
      let filterVersion: VersionListResponseModel | null = null;
      if (versionId) {
        // Check recent versions first
        let ver = versionResponse.data?.find(v => v.id === versionId);
        if (!ver) {
          // Fetch the specific version if not in recent list
          try {
            const versionDetail = await versionsApi.getVersion({ orgId, appGroupId, applicationId, versionId });
            ver = {
              id: versionDetail.id,
              version: versionDetail.version,
              created_at: versionDetail.created_at,
              draft: versionDetail.draft,
            };
          } catch {
            // Version not found, ignore
          }
        }
        filterVersion = ver || null;
        setSelectedVersion(filterVersion);
      }

      await loadDeploys(filterVersion);
    } catch (error: any) {
      alert('Failed to load data: ' + error.message);
    } finally {
      setLoading(false);
    }
  };

  const loadDeploys = async (filterVersion: VersionListResponseModel | null): Promise<void> => {
    const deployResponse = await deploysApi.listDeploys({
      orgId,
      appGroupId,
      applicationId,
      version: filterVersion?.version || undefined,
    });
    setDeploys(deployResponse.data || []);
  };

  const handleVersionFilter = async (version: VersionListResponseModel | null): Promise<void> => {
    setSelectedVersion(version);
    setVersionQuery('');
    setVersionSearchResults(null);
    setLoading(true);
    try {
      await loadDeploys(version);
    } catch (error: any) {
      alert('Failed to load deploys: ' + error.message);
    } finally {
      setLoading(false);
    }

    // Update URL to reflect filter (without full reload)
    if (version) {
      navigate(
        `/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}/versions/${version.id}/deploys`,
        { replace: true }
      );
    } else {
      navigate(
        `/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}/deploys`,
        { replace: true }
      );
    }
  };

  const handleVersionQueryChange = (query: string): void => {
    setVersionQuery(query);

    if (debounceRef.current) {
      clearTimeout(debounceRef.current);
    }

    if (!query) {
      setVersionSearchResults(null);
      return;
    }

    debounceRef.current = setTimeout(async () => {
      setSearchingVersions(true);
      try {
        const response = await versionsApi.listVersions({
          orgId,
          appGroupId,
          applicationId,
          version: query,
          limit: 10,
        });
        setVersionSearchResults(response.data || []);
      } catch {
        setVersionSearchResults([]);
      } finally {
        setSearchingVersions(false);
      }
    }, 300);
  };

  const handleDelete = async (deployId: string): Promise<void> => {
    if (!confirm('Are you sure you want to delete this deploy?')) return;
    try {
      await deploysApi.deleteDeploy({
        orgId,
        appGroupId,
        applicationId,
        deployId
      });
      await loadDeploys(selectedVersion);
    } catch (error: any) {
      alert('Failed to delete deploy: ' + error.message);
    }
  };

  const isSelectedInRecent = selectedVersion && recentVersions.some(v => v.id === selectedVersion.id);

  if (loading) {
    return <div className="text-center py-8">Loading...</div>;
  }

  return (
    <div>

      {/* Version filter */}
      <div className="mb-4 p-3 bg-panel rounded-lg border border-line">
        <div className="flex items-center gap-3 flex-wrap">
          <span className="text-ui font-medium text-dim">Version:</span>
          <button
            onClick={() => handleVersionFilter(null)}
            className={`px-3 py-1 text-ui rounded-full border transition-colors ${
              !selectedVersion
                ? 'bg-info-bg text-info-text border-info-border'
                : 'bg-panel text-dim border-line hover:border-faintest'
            }`}
          >
            All
          </button>
          {recentVersions.map((version) => (
            <button
              key={version.id}
              onClick={() => handleVersionFilter(selectedVersion?.id === version.id ? null : version)}
              className={`px-3 py-1 text-ui rounded-full border font-mono transition-colors ${
                selectedVersion?.id === version.id
                  ? 'bg-info-bg text-info-text border-info-border'
                  : 'bg-panel text-dim border-line hover:border-faintest'
              }`}
            >
              {version.version}
            </button>
          ))}

          {/* Selected version indicator when not in recent list */}
          {selectedVersion && !isSelectedInRecent && (
            <span className="inline-flex items-center gap-1.5 px-3 py-1 text-ui rounded-full border border-info-border bg-info-bg text-info-text font-mono">
              {selectedVersion.version}
              <button
                onClick={() => handleVersionFilter(null)}
                className="hover:text-info-text"
              >
                <svg className="h-3.5 w-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
                </svg>
              </button>
            </span>
          )}

          {/* Version search */}
          <div className="relative">
            <input
              type="text"
              value={versionQuery}
              onChange={(e) => handleVersionQueryChange(e.target.value)}
              placeholder="Search versions..."
              className="w-44 px-3 py-1 text-ui rounded-full border border-line focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent"
            />
            {searchingVersions && (
              <div className="absolute inset-y-0 right-0 flex items-center pr-3">
                <svg className="h-3.5 w-3.5 text-faint animate-spin" fill="none" viewBox="0 0 24 24">
                  <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4" />
                  <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
                </svg>
              </div>
            )}
            {versionSearchResults !== null && (
              <div className="absolute z-10 mt-1 w-56 rounded-lg border border-line bg-panel shadow-lg overflow-hidden">
                {versionSearchResults.length === 0 ? (
                  <div className="px-3 py-2 text-ui text-muted">No versions found</div>
                ) : (
                  <ul className="max-h-48 overflow-y-auto divide-y divide-line-soft">
                    {versionSearchResults.map((version) => (
                      <li key={version.id}>
                        <button
                          onClick={() => handleVersionFilter(version)}
                          className={`w-full text-left px-3 py-2 text-ui hover:bg-panel-2 transition-colors ${
                            selectedVersion?.id === version.id ? 'bg-info-bg text-info-text' : 'text-dim'
                          }`}
                        >
                          <span className="font-mono font-medium">{version.version}</span>
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* One table, not a card per version. Grouping repeated the whole header
          for every version and made a row three times as tall as the same row
          on the overview, which is the other place deploys are listed. The
          version filter above does what the grouping was for. */}
      <section className="overflow-hidden rounded-panel border border-line bg-panel">
        <DeploysTable
          deploys={[...deploys].sort(
            (a, b) => new Date(b.started).getTime() - new Date(a.started).getTime(),
          )}
          colorOf={colorOf}
          basePath={basePath}
          empty={
            selectedVersion
              ? `No deploys of version ${selectedVersion.version}.`
              : 'This application has never been deployed.'
          }
          holds={application ? applicationHolds(application) : undefined}
          onDelete={(deploy) => handleDelete(deploy.id!)}
        />
      </section>
    </div>
  );
}
