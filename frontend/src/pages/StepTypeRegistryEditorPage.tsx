import { useState, useEffect } from 'react';
import { useParams, Link, useNavigate } from 'react-router-dom';
import { stepTypeRegistryApi } from '../api/config';
import { responseStatus } from '../api/responseStatus';
import { ConflictBanner } from '../components/ConflictBanner';
import StepTypeRegistryEditor from '../components/StepTypeRegistryEditor';
import type { StepTypeRegistryDetailResponseModel } from '../generated/src/models';
import { StepTypeEntrySpecToJSON, StepTypeEntrySpecFromJSON } from '../generated/src/models/StepTypeEntrySpec';
import { useOrganization } from '../org/OrganizationContext';


export default function StepTypeRegistryEditorPage() {
  const { orgId, slug: orgSlug } = useOrganization();
  const { stepTypeRegistryId } = useParams<{ stepTypeRegistryId: string }>();
  const navigate = useNavigate();

  if (!orgId || !stepTypeRegistryId) {
    return <div className="text-center py-8">Invalid parameters</div>;
  }

  const [stepTypeRegistry, setStepTypeRegistry] = useState<StepTypeRegistryDetailResponseModel | null>(null);
  const [loading, setLoading] = useState<boolean>(true);
  const [saving, setSaving] = useState<boolean>(false);
  const [editorValue, setEditorValue] = useState<string>('{}');
  const [hasChanges, setHasChanges] = useState<boolean>(false);
  // The ETag of the step type as loaded or last saved, sent back as If-Match
  // so a save never overwrites a change made since.
  const [etag, setEtag] = useState<string | null>(null);
  const [saveStatus, setSaveStatus] = useState<'idle' | 'success' | 'error' | 'conflict'>('idle');
  const [saveMessage, setSaveMessage] = useState<string>('');

  useEffect(() => {
    loadStepTypeRegistry();
  }, [orgId, stepTypeRegistryId]);

  const loadStepTypeRegistry = async (): Promise<void> => {
    try {
      const response = await stepTypeRegistryApi.getStepTypeRegistryRaw({
        orgId,
        stepTypeRegistryId
      });
      const registry = await response.value();
      setEtag(response.raw.headers.get('ETag'));
      setStepTypeRegistry(registry);

      // Convert entry_spec to camelCase JSON for the editor
      const entrySpecJson = StepTypeEntrySpecToJSON(registry.entry_spec);
      const initialValue = JSON.stringify(entrySpecJson, null, 2);
      setEditorValue(initialValue);
      setHasChanges(false);
    } catch (error: any) {
      alert('Failed to load step type registry: ' + error.message);
    } finally {
      setLoading(false);
    }
  };

  const handleEditorChange = (value: string): void => {
    setEditorValue(value);
    setHasChanges(true);
    setSaveStatus('idle');
  };

  const handleSave = async (): Promise<void> => {
    if (!stepTypeRegistry) return;

    try {
      // Validate JSON before saving
      const parsedValue = JSON.parse(editorValue);

      // Validate that the parsed value has the expected structure
      if (!parsedValue || typeof parsedValue !== 'object') {
        throw new Error('Editor value must be an object with inputDefinition and spec fields');
      }

      // Convert from JSON format (camelCase) to TypeScript model format (snake_case)
      const entrySpec = StepTypeEntrySpecFromJSON(parsedValue);

      setSaving(true);
      setSaveStatus('idle');
      const response = await stepTypeRegistryApi.updateStepTypeRegistryRaw({
        orgId,
        stepTypeRegistryId,
        ifMatch: etag ?? undefined,
        updateStepTypeRegistryRequestModel: {
          entry_spec: entrySpec
        }
      });
      setEtag(response.raw.headers.get('ETag'));

      setHasChanges(false);
      setSaveStatus('success');
      setSaveMessage('Step type registry saved successfully!');

      // Auto-clear success message after 5 seconds
      setTimeout(() => {
        setSaveStatus('idle');
      }, 5000);
    } catch (error: any) {
      if (responseStatus(error) === 412) {
        setSaveStatus('conflict');
        return;
      }
      if (error instanceof SyntaxError) {
        setSaveStatus('error');
        setSaveMessage('Invalid JSON: ' + error.message);
      } else {
        setSaveStatus('error');
        setSaveMessage('Failed to save step type registry: ' + error.message);
      }
    } finally {
      setSaving(false);
    }
  };

  const handleCancel = (): void => {
    if (hasChanges) {
      if (window.confirm('You have unsaved changes. Are you sure you want to leave?')) {
        navigate(`/orgs/${orgSlug}/step-type-registry`);
      }
    } else {
      navigate(`/orgs/${orgSlug}/step-type-registry`);
    }
  };

  if (loading) {
    return <div className="text-center py-8">Loading...</div>;
  }

  if (!stepTypeRegistry) {
    return <div className="text-center py-8">Step type registry not found</div>;
  }

  return (
    <div className="flex flex-col h-[calc(100vh-12rem)]">
      <div className="mb-4 flex-shrink-0">
        <Link
          to={`/orgs/${orgSlug}/step-type-registry`}
          className="text-info-text hover:text-info-text text-ui"
        >
          ← Back to Step Type Registry
        </Link>
      </div>

      <div className="mb-4 flex-shrink-0">
        <h1 className="text-title font-semibold text-ink">Step Type Registry</h1>
        <p className="text-dim mt-1 text-ui">
          {stepTypeRegistry.name} - {stepTypeRegistry.type} v{stepTypeRegistry.version}
        </p>
      </div>

      {saveStatus === 'idle' && (
        <div className="mb-4 p-4 bg-info-bg border border-info rounded-md flex-shrink-0">
          <p className="text-ui text-info-text">
            Define the input definition and specification for this step type.
            <strong className="block mt-1">inputDefinition</strong>: Array of input parameter definitions
            <strong className="block mt-1">spec</strong>: The specification that controls how this step type behaves in deployments
          </p>
        </div>
      )}

      {saveStatus === 'success' && (
        <div className="mb-4 p-4 bg-ok-bg border border-ok-border rounded-md flex-shrink-0">
          <div className="flex items-center">
            <svg className="w-5 h-5 text-ok-text mr-2" fill="currentColor" viewBox="0 0 20 20">
              <path fillRule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zm3.707-9.293a1 1 0 00-1.414-1.414L9 10.586 7.707 9.293a1 1 0 00-1.414 1.414l2 2a1 1 0 001.414 0l4-4z" clipRule="evenodd" />
            </svg>
            <p className="text-ui text-ok-text font-medium">{saveMessage}</p>
          </div>
        </div>
      )}

      {saveStatus === 'error' && (
        <div className="mb-4 p-4 bg-err-bg border border-err-border rounded-md flex-shrink-0">
          <div className="flex items-center">
            <svg className="w-5 h-5 text-err-text mr-2" fill="currentColor" viewBox="0 0 20 20">
              <path fillRule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zM8.707 7.293a1 1 0 00-1.414 1.414L8.586 10l-1.293 1.293a1 1 0 101.414 1.414L10 11.414l1.293 1.293a1 1 0 001.414-1.414L11.414 10l1.293-1.293a1 1 0 00-1.414-1.414L10 8.586 8.707 7.293z" clipRule="evenodd" />
            </svg>
            <p className="text-ui text-err-text font-medium">{saveMessage}</p>
          </div>
        </div>
      )}

      {saveStatus === 'conflict' && (
        <ConflictBanner what="step type" onLoadTheirs={() => { setSaveStatus('idle'); loadStepTypeRegistry(); }} />
      )}

      <div className="mb-4 flex-1 min-h-0">
        <StepTypeRegistryEditor
          value={editorValue}
          onChange={handleEditorChange}
          stepType={stepTypeRegistry.type as 'RunDockerContainerV1' | 'RunArgoWorkflowV1' | 'RunKubernetesPodV1'}
        />
      </div>

      <div className="flex gap-2 flex-shrink-0">
        <button
          onClick={handleSave}
          disabled={!hasChanges || saving}
          className="px-4 py-2 bg-ok-bg text-ok-text border border-ok-border rounded-md hover:brightness-95 disabled:opacity-50 disabled:cursor-not-allowed"
        >
          {saving ? 'Saving...' : 'Save Changes'}
        </button>
        <button
          onClick={handleCancel}
          disabled={saving}
          className="px-4 py-2 bg-panel-2 text-dim border border-line rounded-ui-lg hover:bg-hover disabled:opacity-50 disabled:cursor-not-allowed"
        >
          Cancel
        </button>
        {hasChanges && (
          <span className="flex items-center text-ui text-accent-text ml-2">
            <svg className="w-4 h-4 mr-1" fill="currentColor" viewBox="0 0 20 20">
              <path fillRule="evenodd" d="M8.257 3.099c.765-1.36 2.722-1.36 3.486 0l5.58 9.92c.75 1.334-.213 2.98-1.742 2.98H4.42c-1.53 0-2.493-1.646-1.743-2.98l5.58-9.92zM11 13a1 1 0 11-2 0 1 1 0 012 0zm-1-8a1 1 0 00-1 1v3a1 1 0 002 0V6a1 1 0 00-1-1z" clipRule="evenodd" />
            </svg>
            Unsaved changes
          </span>
        )}
      </div>
    </div>
  );
}
