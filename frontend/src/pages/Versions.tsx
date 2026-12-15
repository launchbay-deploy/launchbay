import { useState, useEffect, useMemo, useRef, FormEvent } from 'react';
import { useParams, useNavigate, useLocation, useSearchParams, Link } from 'react-router-dom';
import { applicationsApi, versionsApi } from '../api/config';
import type { VersionListResponseModel, ApplicationDetailResponseModel, ReleaseTreeDetailResponseModel } from '../generated/src/models';
import { Button } from '../components/UI/Button';
import { Card } from '../components/UI/Card';
import { Input } from '../components/UI/Input';
import { Table, Thead, Tbody, Tr, Th, Td } from '../components/UI/Table';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDateTime } from '../utils/datetime';
import { useOrganization } from '../org/OrganizationContext';
import { variableNameProblem } from '../app/variableNames';
import { metadataEditorRows, metadataEditorText } from '../app/versionMetadata';
import { versionTypeIsSemver } from '../app/versionTags';
import { ReleaseTree } from '../app/ReleaseTree';
import { ReleaseTreeLegend, SelectedVersionPanel } from '../app/ReleaseTreePanel';
import { InfoLink } from '../app/InfoLink';
import { resolveSelection } from '../app/releaseTreeSelection';
import { fitReleaseTree, releasesFor, releasesToRequest } from '../app/releaseTreeFit';
import { useElementWidth } from '../app/useElementWidth';
import { useApplication } from '../app/ApplicationContext';

interface VersionFormData {
  version: string;
  metadata: Record<string, any>;
}

type ViewMode = 'list' | 'new' | 'edit';

export default function Versions() {
  const { orgId, slug: orgSlug } = useOrganization();
  const { appGroupId, applicationId, versionId } = useParams<{ appGroupId: string; applicationId: string; versionId: string }>();
  const navigate = useNavigate();
  const location = useLocation();
  const { colorOf } = useApplication();

  if (!orgId || !appGroupId || !applicationId) {
    return <div className="text-center py-8 text-muted">Invalid parameters</div>;
  }

  const { settings } = useUserSettings();

  // Determine view mode from URL
  const getViewMode = (): ViewMode => {
    if (location.pathname.endsWith('/new')) return 'new';
    if (location.pathname.endsWith('/edit')) return 'edit';
    return 'list';
  };
  const viewMode = getViewMode();

  // List or Tree, kept in the URL so a link opens the same view. List is the
  // default, and Tree is only offered when the version type is semver: for
  // any other application ?view=tree is ignored and the list shows as always.
  const [search, setSearch] = useSearchParams();
  const wantsTree = search.get('view') === 'tree';
  // The tree's window: the release versions older than before, or the
  // newest when there is none. Also in the URL.
  const before = search.get('before') ?? undefined;

  const [application, setApplication] = useState<ApplicationDetailResponseModel | null>(null);
  const [versions, setVersions] = useState<VersionListResponseModel[]>([]);
  const [releaseTree, setReleaseTree] = useState<ReleaseTreeDetailResponseModel | null>(null);
  // How many release versions the tree's window asks for: enough to fill the
  // card (see releasesToRequest). The card is not there until the tree has
  // loaded, so the first request sizes it by the viewport, which the card is
  // never wider than; after that it only grows, as the card does.
  const [treeReleases, setTreeReleases] = useState(() => releasesToRequest(window.innerWidth));
  // The window the shown tree was loaded with, and which load is the latest,
  // so a slower earlier response never replaces a later one.
  const loadedReleases = useRef(0);
  const treeLoad = useRef(0);
  // Whether the user opened (true) or folded (false) each column's folded
  // pre-release lines, by column version. Only for this visit.
  const [lineChoices, setLineChoices] = useState<Record<string, boolean>>({});
  const [loading, setLoading] = useState<boolean>(true);
  const [versionForm, setVersionForm] = useState<VersionFormData>({ version: '', metadata: {} });
  const [metadataString, setMetadataString] = useState<string>('{}');
  const [formError, setFormError] = useState<string | null>(null);

  const basePath = `/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}/versions`;

  useEffect(() => {
    loadData();
  }, [orgId, appGroupId, applicationId, viewMode, versionId, wantsTree, before]);

  const treeOffered = versionTypeIsSemver(application ?? undefined);
  const showTree = viewMode === 'list' && wantsTree && treeOffered;

  const chooseView = (view: 'list' | 'tree'): void => {
    const next = new URLSearchParams(search);
    if (view === 'tree') next.set('view', 'tree');
    else {
      next.delete('view');
      next.delete('version');
      next.delete('before');
    }
    setSearch(next);
  };

  // The tree as drawn: the endpoint's window, less its oldest columns when
  // they do not fit the card's width (see fitReleaseTree), spread over the
  // rest of it. It is fitted with every column's folded lines folded, the
  // default view; opening them may make the card scroll.
  const [treeCard, treeCardWidth] = useElementWidth<HTMLElement>();
  // The lowest baseline the tree had on any page of this application, so
  // paging keeps the chart's height.
  const [treeBaseline, setTreeBaseline] = useState(0);
  useEffect(() => setTreeBaseline(0), [applicationId]);
  useEffect(() => {
    if (treeCardWidth !== undefined) setTreeReleases((current) => releasesFor(current, treeCardWidth));
  }, [treeCardWidth]);
  // A wider window, once the card has grown past what was asked for, loads
  // in place: the tree on screen stays until it arrives.
  useEffect(() => {
    if (!releaseTree || treeReleases <= loadedReleases.current) return;
    loadReleaseTree().catch((error: Error) => alert('Failed to load data: ' + error.message));
  }, [treeReleases]);
  const shownTree = useMemo(
    () => (releaseTree && treeCardWidth !== undefined ? fitReleaseTree(releaseTree, treeCardWidth) : releaseTree),
    [releaseTree, treeCardWidth],
  );

  // The version selected on the tree, also in the URL (&version=<full
  // version>) so a link opens the tree with it selected. Nothing is selected
  // until a dot or line label is. Selecting replaces the history entry, so
  // Back leaves the tree rather than stepping through every selection.
  const selection = shownTree ? resolveSelection(shownTree, search.get('version')) : undefined;
  const selectVersion = (version: string): void => {
    const next = new URLSearchParams(search);
    next.set('version', version);
    setSearch(next, { replace: true });
  };

  // Paging keeps the selection while the new window still draws it, and
  // otherwise clears it once that window has loaded. So does a narrower card
  // leaving the selected version's column out.
  const showPage = (page: string | undefined): void => {
    const next = new URLSearchParams(search);
    if (page) next.set('before', page);
    else next.delete('before');
    setSearch(next);
  };
  const selectedVersion = search.get('version');
  useEffect(() => {
    if (shownTree && selectedVersion && !resolveSelection(shownTree, selectedVersion)) {
      const next = new URLSearchParams(search);
      next.delete('version');
      setSearch(next, { replace: true });
    }
  }, [shownTree]);

  // A column's folded lines are open when the user opened them, or, until
  // the user folds them, when the selected build is on one of them.
  const expanded = new Set(Object.entries(lineChoices).filter(([, open]) => open).map(([column]) => column));
  if (selection?.kind === 'pre-release') {
    // A line with no base release is on the start, the column with no version.
    const column = selection.baseRelease ?? '';
    if (lineChoices[column] === undefined) expanded.add(column);
  }
  const toggleLines = (column: string): void => setLineChoices({ ...lineChoices, [column]: !expanded.has(column) });

  const loadReleaseTree = async (): Promise<void> => {
    const load = ++treeLoad.current;
    const releases = treeReleases;
    const tree = await versionsApi.getReleaseTree({ orgId, appGroupId, applicationId, before, releases });
    if (load !== treeLoad.current) return;
    loadedReleases.current = releases;
    setReleaseTree(tree);
  };

  const loadData = async (): Promise<void> => {
    setLoading(true);
    try {
      // Always load application info
      const app = await applicationsApi.getApplication({ orgId, appGroupId, applicationId });
      setApplication(app);

      if (viewMode === 'list' && wantsTree && versionTypeIsSemver(app)) {
        await loadReleaseTree();
      } else if (viewMode === 'list') {
        const versionResponse = await versionsApi.listVersions({ orgId, appGroupId, applicationId });
        setVersions(versionResponse.data || []);
      } else if (viewMode === 'edit' && versionId) {
        const version = await versionsApi.getVersion({ orgId, appGroupId, applicationId, versionId });
        // The field starts from what the version carries: saving sends the
        // field as it stands, so an empty one would wipe the metadata.
        setVersionForm({ version: version.version || '', metadata: version.metadata ?? {} });
        setMetadataString(metadataEditorText(version.metadata));
        setFormError(null);
      } else if (viewMode === 'new') {
        setVersionForm({ version: '', metadata: {} });
        setMetadataString('{}');
        setFormError(null);
      }
    } catch (error: any) {
      alert('Failed to load data: ' + error.message);
    } finally {
      setLoading(false);
    }
  };

  const handleSubmit = async (e: FormEvent<HTMLFormElement>): Promise<void> => {
    e.preventDefault();
    setFormError(null);

    // Parse metadata JSON
    let metadata = {};
    try {
      metadata = JSON.parse(metadataString);
    } catch (error: any) {
      setFormError('Invalid JSON in metadata field: ' + error.message);
      return;
    }

    // Top-level keys become template variables (version.metadata.<key>) when
    // the version is deployed.
    // The API refuses one that cannot be; saying so here names the fix.
    if (metadata && typeof metadata === 'object' && !Array.isArray(metadata)) {
      const keyProblem = variableNameProblem('metadata key', Object.keys(metadata));
      if (keyProblem) {
        setFormError(keyProblem);
        return;
      }
    }

    try {
      const requestData = {
        ...versionForm,
        metadata
      };

      if (viewMode === 'edit' && versionId) {
        await versionsApi.updateVersion({
          orgId,
          appGroupId,
          applicationId,
          versionId,
          updateVersionRequestModel: requestData
        });
      } else {
        await versionsApi.createVersion({
          orgId,
          appGroupId,
          applicationId,
          createVersionRequestModel: requestData
        });
      }
      navigate(basePath);
    } catch (error: any) {
      // Extract detail from 422 responses
      let errorMessage = 'Failed to save version';
      if (error.response) {
        try {
          const errorData = await error.response.json();
          if (errorData.detail) {
            errorMessage = errorData.detail;
          }
        } catch {
          // If we can't parse the response, use the original error message
          errorMessage = error.message || errorMessage;
        }
      } else {
        errorMessage = error.message || errorMessage;
      }
      setFormError(errorMessage);
    }
  };

  const handleDelete = async (id: string): Promise<void> => {
    if (!confirm('Are you sure you want to delete this version?')) return;
    try {
      await versionsApi.deleteVersion({ orgId, appGroupId, applicationId, versionId: id });
      loadData();
    } catch (error: any) {
      alert('Failed to delete version: ' + error.message);
    }
  };

  if (loading) {
    return <div className="text-center py-8 text-muted">Loading...</div>;
  }

  return (
    <div>
      {/* No page title in list mode: the application header names the
          application and the tab bar names the section, so a heading here
          would be the third time. The form modes still need one. */}
      <div className="flex items-center justify-between mb-4">
        <div className="flex items-center gap-2">
          {viewMode !== 'list' && (
            <h1 className="text-title font-semibold text-ink">
              {viewMode === 'new' ? 'New Version' : 'Edit Version'}
            </h1>
          )}
          {viewMode === 'list' && (
            <button
              onClick={loadData}
              className="rounded-ui p-1 text-faint transition-colors hover:bg-hover hover:text-ink"
              title="Refresh versions"
              aria-label="Refresh versions"
            >
              <svg className="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15" />
              </svg>
            </button>
          )}
          {viewMode === 'list' && treeOffered && (
            <div role="group" aria-label="View" className="flex rounded-ui-lg border border-line bg-panel p-0.5">
              {(['list', 'tree'] as const).map((view) => {
                const active = view === 'tree' ? showTree : !showTree;
                return (
                  <button
                    key={view}
                    type="button"
                    aria-pressed={active}
                    onClick={() => chooseView(view)}
                    className={`rounded-ui px-3 py-1 text-ui transition-colors ${active ? 'bg-ink text-panel' : 'text-dim hover:text-ink'}`}
                  >
                    {view === 'list' ? 'List' : 'Tree'}
                  </button>
                );
              })}
            </div>
          )}
        </div>
        {viewMode === 'list' && (
          <Button onClick={() => navigate(`${basePath}/new`)}>
            New Version
          </Button>
        )}
      </div>

      {(viewMode === 'new' || viewMode === 'edit') && (
        <Card className="mb-6">
          <form onSubmit={handleSubmit} className="space-y-6">
            {formError && (
              <div className="rounded-lg bg-err-bg border border-err-border p-4">
                <p className="text-ui text-err-text">{formError}</p>
              </div>
            )}
            <Input
              label="Version"
              type="text"
              value={versionForm.version}
              onChange={(e) => setVersionForm({ ...versionForm, version: e.target.value })}
              placeholder="v1.0.0"
              required
            />

            <div>
              <label className="block text-ui font-medium text-dim mb-1">
                Metadata (JSON)
                <span className="text-faint font-normal ml-2 text-ui-sm">Optional</span>
              </label>
              <textarea
                value={metadataString}
                onChange={(e) => setMetadataString(e.target.value)}
                className="block w-full rounded-lg border-line px-3 py-2 font-mono text-ui focus:border-accent focus:ring-accent"
                placeholder='{"key": "value"}'
                rows={metadataEditorRows(metadataString)}
              />
              <p className="mt-1 text-ui-sm text-muted">
                Enter additional metadata as valid JSON. Example: {`{"buildNumber": "123", "gitCommit": "abc123"}`}
              </p>
            </div>

            <div className="flex justify-end gap-2">
              <Button variant="secondary" type="button" onClick={() => navigate(basePath)}>
                Cancel
              </Button>
              <Button type="submit">
                {viewMode === 'edit' ? 'Update Version' : 'Create Version'}
              </Button>
            </div>
          </form>
        </Card>
      )}

      {showTree && shownTree && (
        <div className="flex flex-col gap-5">
          <ReleaseTree
            tree={shownTree}
            cardRef={treeCard}
            fillWidth={treeCardWidth}
            minBaseline={treeBaseline}
            onBaseline={(y) => setTreeBaseline((lowest) => Math.max(lowest, y))}
            colorOf={colorOf}
            selection={selection}
            onSelect={selectVersion}
            expanded={expanded}
            onToggleLines={toggleLines}
            onPage={showPage}
          />
          {(shownTree.columns ?? []).length > 0 && (
            <div className="flex flex-wrap gap-5">
              {selection ? (
                <SelectedVersionPanel
                  tree={shownTree}
                  selection={selection}
                  colorOf={colorOf}
                  deployPath={`/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}/new-deploy`}
                  onSelect={selectVersion}
                />
              ) : (
                <section
                  aria-label="Selected version"
                  className="flex min-w-0 flex-[999_1_560px] items-center rounded-panel border border-dashed border-line px-5 py-[18px] text-ui text-dim-2"
                >
                  Select a dot or a line label to see that version here.
                </section>
              )}
              <ReleaseTreeLegend shadingKey={shownTree.shading_key} linkageKey={shownTree.linkage_key} start={(shownTree.columns ?? []).some((c) => c.start)} />
            </div>
          )}
        </div>
      )}

      {viewMode === 'list' && !showTree && (
        <Card noPadding>
          <Table>
            <Thead>
              <Tr>
                <Th>Version</Th>
                <Th>Created</Th>
                {application?.info_url_key && <Th>Info</Th>}
                <Th align="right">Actions</Th>
              </Tr>
            </Thead>
            <Tbody>
              {versions.map((version) => (
                <Tr key={version.id}>
                  <Td className="font-medium text-ink">{version.version}</Td>
                  <Td className="text-muted">
                    {formatDateTime(version.created_at, settings)}
                  </Td>
                  {application?.info_url_key && (
                    <Td className="max-w-[220px]">
                      <InfoLink url={version.info_url} />
                    </Td>
                  )}
                  <Td align="right">
                    <div className="flex justify-end space-x-2">
                      <Button
                        variant="secondary"
                        size="sm"
                        onClick={() => navigate(`/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}/versions/${version.id}/deploys`)}
                      >
                        Deploys
                      </Button>
                      <Button
                        variant="secondary"
                        size="sm"
                        onClick={() => navigate(`${basePath}/${version.id}/edit`)}
                      >
                        Edit
                      </Button>
                      <Button
                        variant="danger"
                        size="sm"
                        onClick={() => handleDelete(version.id!)}
                      >
                        Delete
                      </Button>
                    </div>
                  </Td>
                </Tr>
              ))}
              {versions.length === 0 && (
                <Tr>
                  <Td className="text-center text-muted py-8" colSpan={application?.info_url_key ? 4 : 3} align="center">
                    No versions found. Create one to get started.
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
