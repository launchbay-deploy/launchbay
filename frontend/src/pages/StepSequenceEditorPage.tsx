import { useState, useEffect } from 'react';
import { useParams, Link, useNavigate } from 'react-router-dom';
import { applicationsApi } from '../api/config';
import { responseStatus } from '../api/responseStatus';
import { ConflictBanner } from '../components/ConflictBanner';
import StepSequenceEditor from '../components/StepSequenceEditor';
import { initialStepSequence } from '../app/stepSequenceDraft';
import { useOrganization } from '../org/OrganizationContext';

export default function StepSequenceEditorPage() {
  const { orgId, slug: orgSlug } = useOrganization();
  const { appGroupId, applicationId } = useParams<{ appGroupId: string; applicationId: string }>();
  const navigate = useNavigate();

  if (!orgId || !appGroupId || !applicationId) {
    return <div className="text-center py-8">Invalid parameters</div>;
  }

  // The ETag of the step sequence as last loaded or saved. A save sends it
  // back, and is refused if someone else saved in between.
  const [etag, setEtag] = useState<string | null>(null);
  const [found, setFound] = useState<boolean>(false);
  const [loading, setLoading] = useState<boolean>(true);
  const [saving, setSaving] = useState<boolean>(false);
  const [editorValue, setEditorValue] = useState<string>('{}');
  const [hasChanges, setHasChanges] = useState<boolean>(false);
  // The application has no step sequence saved, so deploys of it are refused.
  const [noSavedSequence, setNoSavedSequence] = useState<boolean>(false);
  const [saveStatus, setSaveStatus] = useState<'idle' | 'success' | 'error' | 'conflict'>('idle');
  const [saveMessage, setSaveMessage] = useState<string>('');

  useEffect(() => {
    loadStepSequence();
  }, [orgId, appGroupId, applicationId]);

  const loadStepSequence = async (): Promise<void> => {
    try {
      const response = await applicationsApi.getStepSequenceDefinitionRaw({
        orgId,
        appGroupId,
        applicationId
      });
      const stored = await response.value();
      setEtag(response.raw.headers.get('ETag'));
      setFound(true);

      // The saved step sequence, or, for an application without one, the
      // example as an unsaved change that can be saved as it is.
      const initial = initialStepSequence(stored.step_sequence_definition);
      setEditorValue(initial.text);
      setHasChanges(!initial.saved);
      setNoSavedSequence(!initial.saved);
    } catch (error: any) {
      alert('Failed to load step sequence: ' + error.message);
    } finally {
      setLoading(false);
    }
  };

  const handleEditorChange = (value: string): void => {
    setEditorValue(value);
    setHasChanges(true);
    setSaveStatus('idle');
  };

  // describeSaveError reads the API's explanation out of the response body.
  const describeSaveError = async (error: any): Promise<string> => {
    try {
      const body = await error.response?.json();
      const detail = body?.detail;
      const causes = (body?.errors ?? [])
        .map((cause: any) => cause?.message)
        .filter(Boolean)
        .join('; ');
      const explanation = [detail, causes].filter(Boolean).join(': ');
      if (explanation) return explanation;
    } catch {
      // Fall through to the generic message below.
    }
    return 'Failed to save step sequence: ' + error.message;
  };

  const handleSave = async (): Promise<void> => {
    try {
      // Validate JSON before saving
      const parsedValue = JSON.parse(editorValue);

      setSaving(true);
      setSaveStatus('idle');
      const response = await applicationsApi.updateStepSequenceDefinitionRaw({
        orgId,
        appGroupId,
        applicationId,
        ifMatch: etag ?? undefined,
        updateStepSequenceDefinitionRequestModel: {
          step_sequence_definition: parsedValue
        }
      });
      setEtag(response.raw.headers.get('ETag'));

      setHasChanges(false);
      setNoSavedSequence(false);
      setSaveStatus('success');
      setSaveMessage('Step sequence saved successfully!');

      // Auto-clear success message after 5 seconds
      setTimeout(() => {
        setSaveStatus('idle');
      }, 5000);
    } catch (error: any) {
      if (responseStatus(error) === 412) {
        setSaveStatus('conflict');
        return;
      }
      setSaveStatus('error');
      if (error instanceof SyntaxError) {
        setSaveMessage('Invalid JSON: ' + error.message);
      } else {
        // The API explains a rejected step sequence in the response body,
        // which is the part worth reading: which secret, which step, and what
        // to write instead. The bare fetch message says only "Bad Request".
        setSaveMessage(await describeSaveError(error));
      }
    } finally {
      setSaving(false);
    }
  };

  const handleCancel = (): void => {
    if (hasChanges) {
      if (window.confirm('You have unsaved changes. Are you sure you want to leave?')) {
        navigate(`/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}`);
      }
    } else {
      navigate(`/orgs/${orgSlug}/application-groups/${appGroupId}/applications/${applicationId}`);
    }
  };

  if (loading) {
    return <div className="text-center py-8">Loading...</div>;
  }

  if (!found) {
    return <div className="text-center py-8">Application not found</div>;
  }

  return (
    <div className="flex flex-col h-[calc(100vh-12rem)]">

      {noSavedSequence && (
        <div role="status" className="mb-4 p-4 bg-accent-bg border border-accent-border rounded-md flex-shrink-0">
          <p className="text-ui text-accent-text">
            This application has no step sequence yet, so deploys of it are refused. The example below is not
            saved: save it as it is, or edit it first.
          </p>
        </div>
      )}

      {saveStatus === 'idle' && !noSavedSequence && (
        <div className="mb-4 p-4 bg-info-bg border border-info rounded-md flex-shrink-0">
          <p className="text-ui text-info-text">
            Define the step sequence for this application. The step sequence controls the deployment workflow and hooks.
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
          <div className="flex items-start">
            <svg className="w-5 h-5 text-err-text mr-2 flex-shrink-0 mt-0.5" fill="currentColor" viewBox="0 0 20 20">
              <path fillRule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zM8.707 7.293a1 1 0 00-1.414 1.414L8.586 10l-1.293 1.293a1 1 0 101.414 1.414L10 11.414l1.293 1.293a1 1 0 001.414-1.414L11.414 10l1.293-1.293a1 1 0 00-1.414-1.414L10 8.586 8.707 7.293z" clipRule="evenodd" />
            </svg>
            {/* A rejected step sequence can list several problems at once, so
                the message wraps rather than being clipped to one line. */}
            <p className="text-ui text-err-text font-medium whitespace-pre-wrap break-words">{saveMessage}</p>
          </div>
        </div>
      )}

      {saveStatus === 'conflict' && (
        <ConflictBanner what="step sequence" onLoadTheirs={() => { setSaveStatus('idle'); loadStepSequence(); }} />
      )}

      <div className="mb-4 flex-1 min-h-0">
        <StepSequenceEditor
          value={editorValue}
          onChange={handleEditorChange}
          orgId={orgId}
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
