import { useState, useEffect } from 'react';
import { useParams, Link, useNavigate } from 'react-router-dom';
import { applicationsApi, dimensionGroupsApi } from '../api/config';
import type {
  ApplicationDetailResponseModel,
  DeploymentRequirements,
  DimensionConfig,
  VersionRequirements,
} from '../generated/src/models';
import { Button } from '../components/UI/Button';
import { Input } from '../components/UI/Input';
import { Checkbox } from '../components/UI/Checkbox';
import { Select } from '../components/UI/Select';
import { responseDetail, responseLocatedProblems, responseStatus } from '../api/responseStatus';
import { ConflictBanner } from '../components/ConflictBanner';
import { problemsByRule, unfinishedMatches } from '../app/deploymentRules';
import VersionRequirementsEditor from '../components/VersionRequirementsEditor';
import DeploymentRequirementsEditor from '../components/DeploymentRequirementsEditor';
import DimensionGroupReassign from '../components/DimensionGroupReassign';
import DeployFreezes from '../components/DeployFreezes';
import InvalidDeploysCleanup from '../components/InvalidDeploysCleanup';
import { useOrganization } from '../org/OrganizationContext';
import { useApplicationGroups } from '../contexts/ApplicationGroupsContext';
import { useApplication } from '../app/ApplicationContext';
import { keepMetadataKey, metadataKeyOptions } from '../app/metadataKeySetting';

export default function ApplicationSettings() {
  const { orgId, slug: orgSlug } = useOrganization();
  const { appGroupId, applicationId } = useParams<{ appGroupId: string; applicationId: string }>();
  const navigate = useNavigate();
  const { refreshApplications } = useApplicationGroups();
  // The header above the tabs reads the application from here, and names its
  // dimension group, so it is reloaded whenever this tab changes either.
  const { refresh: refreshHeader } = useApplication();

  if (!orgId || !appGroupId || !applicationId) {
    return <div className="text-center py-8 text-muted">Invalid parameters</div>;
  }

  const [application, setApplication] = useState<ApplicationDetailResponseModel | null>(null);
  const [loading, setLoading] = useState<boolean>(true);
  const [saving, setSaving] = useState<boolean>(false);
  const [hasChanges, setHasChanges] = useState<boolean>(false);
  const [saveStatus, setSaveStatus] = useState<'idle' | 'success' | 'error' | 'conflict'>('idle');
  // The ETag of the application's settings as loaded or last saved, sent back
  // as If-Match so a save never overwrites a change made since.
  const [etag, setEtag] = useState<string | null>(null);
  const [saveMessage, setSaveMessage] = useState<string>('');
  // A refused save's problems with a deployment rule, by the rule's index;
  // cleared on the next change, since removing a rule moves the others.
  const [ruleProblems, setRuleProblems] = useState<Map<number, string[]>>(new Map());

  // Form state
  const [name, setName] = useState<string>('');
  const [versionRequirements, setVersionRequirements] = useState<VersionRequirements | undefined>(undefined);
  const [deploymentRequirements, setDeploymentRequirements] = useState<DeploymentRequirements | undefined>(undefined);
  const [allowForcedDeploys, setAllowForcedDeploys] = useState<boolean>(false);
  // The Shading Key, '' for none.
  const [shadingKey, setShadingKey] = useState<string>('');
  // The Linkage Key, '' for none.
  const [linkageKey, setLinkageKey] = useState<string>('');
  // The Info URL Key, '' for none. Free text: it need not be a declared key.
  const [infoUrlKey, setInfoUrlKey] = useState<string>('');
  // The application's dimension group, whose dimensions and values the
  // deployment rules pick from.
  const [dimensionGroupConfig, setDimensionGroupConfig] = useState<DimensionConfig | undefined>(undefined);
  const [dimensionGroupError, setDimensionGroupError] = useState<string | null>(null);
  // A dimension added to a rule without a value: the save would match no
  // deploy target, so it waits until each one is picked or removed.
  const unfinished = unfinishedMatches(deploymentRequirements);

  const basePath = `/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}`;

  useEffect(() => {
    loadApplication();
  }, [orgId, appGroupId, applicationId]);

  const dimensionGroupId = application?.dimension_group_id;
  useEffect(() => {
    if (!dimensionGroupId) return;
    let current = true;
    const loadDimensionGroup = async (): Promise<void> => {
      setDimensionGroupConfig(undefined);
      setDimensionGroupError(null);
      try {
        const group = await dimensionGroupsApi.getDimensionGroup({ orgId, dimensionGroupId });
        if (current) setDimensionGroupConfig(group.config);
      } catch (error: unknown) {
        if (current) setDimensionGroupError(await responseDetail(error));
      }
    };
    void loadDimensionGroup();
    return () => {
      current = false;
    };
  }, [orgId, dimensionGroupId]);

  const loadApplication = async (): Promise<void> => {
    try {
      const response = await applicationsApi.getApplicationRaw({
        orgId,
        appGroupId,
        applicationId
      });
      const app = await response.value();
      setEtag(response.raw.headers.get('ETag'));
      setApplication(app);
      setName(app.name);
      setVersionRequirements(app.version_requirements);
      setDeploymentRequirements(app.deployment_requirements);
      setAllowForcedDeploys(app.allow_forced_deploys);
      setShadingKey(app.shading_key ?? '');
      setLinkageKey(app.linkage_key ?? '');
      setInfoUrlKey(app.info_url_key ?? '');
    } catch (error: any) {
      alert('Failed to load application: ' + error.message);
    } finally {
      setLoading(false);
    }
  };

  const handleNameChange = (value: string) => {
    setName(value);
    setHasChanges(true);
    setSaveStatus('idle');
  };

  const handleVersionRequirementsChange = (value: VersionRequirements) => {
    setVersionRequirements(value);
    // Removing or renaming the shading or linkage key's metadata requirement
    // turns that setting off, saved together with the requirements.
    setShadingKey((key) => keepMetadataKey(key, value));
    setLinkageKey((key) => keepMetadataKey(key, value));
    setHasChanges(true);
    setSaveStatus('idle');
  };

  const handleDeploymentRequirementsChange = (value: DeploymentRequirements | undefined) => {
    setDeploymentRequirements(value);
    setRuleProblems(new Map());
    setHasChanges(true);
    setSaveStatus('idle');
  };

  const handleSave = async (): Promise<void> => {
    try {
      setSaving(true);
      setSaveStatus('idle');
      setRuleProblems(new Map());

      const response = await applicationsApi.updateApplicationRaw({
        orgId,
        appGroupId,
        applicationId,
        ifMatch: etag ?? undefined,
        updateApplicationRequestModel: {
          name,
          version_requirements: versionRequirements,
          deployment_requirements: deploymentRequirements,
          allow_forced_deploys: allowForcedDeploys,
          shading_key: shadingKey,
          linkage_key: linkageKey,
          info_url_key: infoUrlKey.trim(),
        }
      });

      const updated = await response.value();
      setEtag(response.raw.headers.get('ETag'));
      setApplication(updated);
      setName(updated.name);
      setShadingKey(updated.shading_key ?? '');
      setLinkageKey(updated.linkage_key ?? '');
      setInfoUrlKey(updated.info_url_key ?? '');
      setHasChanges(false);
      setSaveStatus('success');
      setSaveMessage('Application settings saved successfully!');

      // The name shows in the header above the tabs and in the sidebar.
      void refreshHeader();
      void refreshApplications(appGroupId);

      setTimeout(() => {
        setSaveStatus('idle');
      }, 5000);
    } catch (error: unknown) {
      if (responseStatus(error) === 412) {
        setSaveStatus('conflict');
        return;
      }
      const { byRule, other } = problemsByRule(await responseLocatedProblems(error));
      setRuleProblems(byRule);
      setSaveStatus('error');
      setSaveMessage(
        'Failed to save: ' +
          [await responseDetail(error), ...other].join('; ') +
          (byRule.size > 0 ? ' (see the deployment rules below)' : ''),
      );
    } finally {
      setSaving(false);
    }
  };

  const handleCancel = (): void => {
    if (hasChanges) {
      if (window.confirm('You have unsaved changes. Are you sure you want to leave?')) {
        navigate(basePath);
      }
    } else {
      navigate(basePath);
    }
  };

  if (loading) {
    return <div className="text-center py-8 text-muted">Loading...</div>;
  }

  if (!application) {
    return <div className="text-center py-8 text-muted">Application not found</div>;
  }

  return (
    <div>
      <div className="flex justify-between items-center mb-6">
        <div>
          <h1 className="text-ui-lg font-semibold text-ink">Application Settings</h1>
        </div>
        <div className="flex gap-2 items-center">
          {unfinished.length > 0 && (
            <span className="text-ui text-err-text mr-2">Finish the deployment rules below to save</span>
          )}
          {hasChanges && unfinished.length === 0 && (
            <span className="flex items-center text-ui text-accent-text mr-2">
              <svg className="w-4 h-4 mr-1" fill="currentColor" viewBox="0 0 20 20">
                <path fillRule="evenodd" d="M8.257 3.099c.765-1.36 2.722-1.36 3.486 0l5.58 9.92c.75 1.334-.213 2.98-1.742 2.98H4.42c-1.53 0-2.493-1.646-1.743-2.98l5.58-9.92zM11 13a1 1 0 11-2 0 1 1 0 012 0zm-1-8a1 1 0 00-1 1v3a1 1 0 002 0V6a1 1 0 00-1-1z" clipRule="evenodd" />
              </svg>
              Unsaved changes
            </span>
          )}
          <Button
            variant="secondary"
            onClick={handleCancel}
            disabled={saving}
          >
            Cancel
          </Button>
          <Button
            onClick={handleSave}
            disabled={!hasChanges || saving || unfinished.length > 0}
            title={unfinished.length > 0 ? unfinished.join('\n') : undefined}
          >
            {saving ? 'Saving...' : 'Save Changes'}
          </Button>
        </div>
      </div>

      {saveStatus === 'success' && (
        <div className="mb-6 p-4 bg-ok-bg border border-ok-border rounded-lg">
          <div className="flex items-center">
            <svg className="w-5 h-5 text-ok-text mr-2" fill="currentColor" viewBox="0 0 20 20">
              <path fillRule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zm3.707-9.293a1 1 0 00-1.414-1.414L9 10.586 7.707 9.293a1 1 0 00-1.414 1.414l2 2a1 1 0 001.414 0l4-4z" clipRule="evenodd" />
            </svg>
            <p className="text-ui text-ok-text font-medium">{saveMessage}</p>
          </div>
        </div>
      )}

      {saveStatus === 'conflict' && (
        <ConflictBanner what="application's settings" onLoadTheirs={() => { setSaveStatus('idle'); loadApplication(); }} />
      )}

      {saveStatus === 'error' && (
        <div className="mb-6 p-4 bg-err-bg border border-err-border rounded-lg">
          <div className="flex items-center">
            <svg className="w-5 h-5 text-err-text mr-2" fill="currentColor" viewBox="0 0 20 20">
              <path fillRule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zM8.707 7.293a1 1 0 00-1.414 1.414L8.586 10l-1.293 1.293a1 1 0 101.414 1.414L10 11.414l1.293 1.293a1 1 0 001.414-1.414L11.414 10l1.293-1.293a1 1 0 00-1.414-1.414L10 8.586 8.707 7.293z" clipRule="evenodd" />
            </svg>
            <p className="text-ui text-err-text font-medium">{saveMessage}</p>
          </div>
        </div>
      )}

      <div className="mb-8 max-w-xl">
        <h2 className="text-ui-lg font-semibold text-ink mb-3">Name</h2>
        <Input
          label="Application name"
          value={name}
          onChange={(e) => handleNameChange(e.target.value)}
          required
        />
        <p className="mt-1 text-ui-sm text-muted">
          Unique within the application group, ignoring case. The application's ID never changes, but scripts and
          Claude conversations that refer to it by name will need the new one.
        </p>
      </div>

      <DimensionGroupReassign
        orgId={orgId}
        orgSlug={orgSlug}
        appGroupId={appGroupId}
        application={application}
        etag={etag}
        onReassigned={(updated, newEtag) => {
          // The reassign named the version this page loaded, so the form's
          // settings are still the stored ones, now on the new group.
          setEtag(newEtag);
          setApplication(updated);
          void refreshHeader();
          void refreshApplications(appGroupId);
        }}
      />

      {/* Keyed on the dimension group, so a reassign recounts what is invalid. */}
      <InvalidDeploysCleanup
        key={application.dimension_group_id}
        orgId={orgId}
        appGroupId={appGroupId}
        applicationId={applicationId}
        onDeleted={() => {
          void refreshHeader();
          void refreshApplications(appGroupId);
        }}
      />

      <DeployFreezes
        orgId={orgId}
        appGroupId={appGroupId}
        applicationId={applicationId}
        dimensionGroupConfig={dimensionGroupConfig}
        onChanged={() => void refreshHeader()}
      />

      {/* Version Requirements - Form UI */}
      <div className="mb-8">
        <h2 className="text-ui-lg font-semibold text-ink mb-3">Version Requirements</h2>
        <VersionRequirementsEditor
          value={versionRequirements}
          onChange={handleVersionRequirementsChange}
        />
      </div>

      {/* Shading Key */}
      <div className="mb-8 max-w-xl">
        <h2 className="text-ui-lg font-semibold text-ink mb-3">Shading Key</h2>
        <Select
          label="Shade the release tree by"
          value={shadingKey}
          onChange={(e) => {
            setShadingKey(e.target.value);
            setHasChanges(true);
            setSaveStatus('idle');
          }}
        >
          <option value="">None</option>
          {metadataKeyOptions(versionRequirements).map((key) => (
            <option key={key} value={key}>
              {key}
            </option>
          ))}
        </Select>
        <p className="mt-1 text-ui-sm text-muted">
          One of the version metadata keys declared above. On the Versions tab's release tree, versions that share a
          value for it, such as a hash of the database migrations, are shaded together; versions without a value are
          left unshaded. It does not affect what may be deployed.
        </p>
      </div>

      {/* Linkage Key */}
      <div className="mb-8 max-w-xl">
        <h2 className="text-ui-lg font-semibold text-ink mb-3">Linkage Key</h2>
        <Select
          label="Link the same build by"
          value={linkageKey}
          onChange={(e) => {
            setLinkageKey(e.target.value);
            setHasChanges(true);
            setSaveStatus('idle');
          }}
        >
          <option value="">None</option>
          {metadataKeyOptions(versionRequirements).map((key) => (
            <option key={key} value={key}>
              {key}
            </option>
          ))}
        </Select>
        <p className="mt-1 text-ui-sm text-muted">
          One of the version metadata keys declared above, such as the commit a version was built from. When exactly
          one pre-release and one release share a value, the release tree draws a line from the pre-release to the
          release it became. Two releases, or three versions or more, sharing a value are flagged as a conflict. It does
          not affect what may be deployed.
        </p>
      </div>

      {/* Info URL Key */}
      <div className="mb-8 max-w-xl">
        <h2 className="text-ui-lg font-semibold text-ink mb-3">Info URL Key</h2>
        <Input
          label="Link each version to more about it by"
          value={infoUrlKey}
          placeholder="pr_url"
          onChange={(e) => {
            setInfoUrlKey(e.target.value);
            setHasChanges(true);
            setSaveStatus('idle');
          }}
        />
        <p className="mt-1 text-ui-sm text-muted">
          A version metadata key whose value is a web address with more about the version, such as its pull request or CI
          run. It need not be one of the keys declared above, since not every version has one. Versions with an http or
          https address for it link to it from the version list and the release tree; leave empty for none.
        </p>
      </div>

      {/* Deployment Requirements */}
      <div className="mb-8">
        <h2 className="text-ui-lg font-semibold text-ink mb-3">Deployment Requirements</h2>
        <label className="mb-4 flex items-start gap-2.5 rounded-panel border border-line bg-panel-2 p-3">
          <Checkbox
            label="Allow forced deploys"
            checked={allowForcedDeploys}
            onChange={(checked) => {
              setAllowForcedDeploys(checked);
              setHasChanges(true);
              setSaveStatus('idle');
            }}
            className="mt-0.5"
          />
          <span className="flex flex-col gap-0.5">
            <span className="text-ui font-medium text-ink">Allow forced deploys</span>
            <span className="text-ui-sm text-muted">
              Lets a deploy be forced past the deployment rules below, with a reason. Every forced deploy records
              who forced it, why, and which rules it broke.
            </span>
          </span>
        </label>
        {dimensionGroupError && (
          <p role="alert" className="mb-4 text-ui-sm text-err-text">
            Could not load the dimension group, so deployment rules cannot pick dimensions or values:{' '}
            {dimensionGroupError}
          </p>
        )}
        <DeploymentRequirementsEditor
          value={deploymentRequirements}
          onChange={handleDeploymentRequirementsChange}
          ruleProblems={ruleProblems}
          dimensionGroupConfig={dimensionGroupConfig}
          versionRequirements={versionRequirements}
        />
      </div>
    </div>
  );
}
