import { useEffect, useMemo, useRef, useState } from 'react';
import { applicationsApi } from '../api/config';
import { responseDetail, responseStatus } from '../api/responseStatus';
import { ConflictBanner } from '../components/ConflictBanner';
import { useApplication } from '../app/ApplicationContext';
import {
  editorText,
  readEditedDocument,
  refusalProblems,
  strandedEntries,
  targetVariablesSchema,
  type RefusalCause,
} from '../app/targetVariables';
import { previewTable, type PreviewCell, type PreviewTable } from '../app/targetVariablesPreview';
import JsonYamlEditor from '../components/JsonYamlEditor';
import { Button } from '../components/UI/Button';
import type { TargetVariablesResponseModel } from '../generated/src/models';
import { ResponseError } from '../generated/src/runtime';
import { useUnsavedChangesGuard } from '../hooks/useUnsavedChangesGuard';

type Refusal = { summary: string; problems: string[] };

/** How long typing has to pause before the document is previewed. */
const PREVIEW_DELAY_MS = 400;

/**
 * What the table beside the editor shows: the preview of a document, or why
 * there is none. text is the document it is about, so a preview of an earlier
 * one can be told apart while the next is on its way.
 */
type Preview = { text: string; table?: PreviewTable; refusal?: Refusal };

/**
 * The Variables tab: the application's target variables, edited as one
 * document (JSON or YAML, by the editor's toggle) and saved as a whole. See Target Variable in backend/CONTEXT.md.
 */
export default function TargetVariables() {
  const { orgId, appGroupId, applicationId, dimensionGroup } = useApplication();

  const [saved, setSaved] = useState<TargetVariablesResponseModel | undefined>();
  const [loadError, setLoadError] = useState<string | undefined>();
  // The editor's document as JSON. It opens as JSON, like every other
  // editor in the app, and its toggle shows it as YAML.
  const [text, setText] = useState<string | undefined>();
  const [saving, setSaving] = useState(false);
  const [refusal, setRefusal] = useState<Refusal | undefined>();
  const [justSaved, setJustSaved] = useState(false);
  // The ETag of the document as loaded or last saved, sent back as If-Match
  // so a save never overwrites a change made since; whether a save was
  // refused because of one; and how many times the person has asked to load
  // the stored document again, which reruns the load below.
  const [etag, setEtag] = useState<string | null>(null);
  const [conflict, setConflict] = useState(false);
  const [reloads, setReloads] = useState(0);
  const loadTheirVersion = () => setReloads((n) => n + 1);

  useEffect(() => {
    let cancelled = false;
    setSaved(undefined);
    setText(undefined);
    setLoadError(undefined);
    applicationsApi
      .getTargetVariablesRaw({ orgId, appGroupId, applicationId })
      .then(async (response) => {
        const result = await response.value();
        if (cancelled) return;
        setEtag(response.raw.headers.get('ETag'));
        setConflict(false);
        setSaved(result);
        setText(editorText(result));
      })
      .catch(async (err) => {
        if (!cancelled) setLoadError(await responseDetail(err));
      });
    return () => {
      cancelled = true;
    };
  }, [orgId, appGroupId, applicationId, reloads]);

  // Preview the document as it is typed. Only the answer to the latest request
  // is shown: an earlier one arriving late would describe text that is gone.
  const [preview, setPreview] = useState<Preview | undefined>();
  const latestPreview = useRef(0);
  useEffect(() => {
    if (text === undefined) return;
    const id = ++latestPreview.current;
    const edited = readEditedDocument(text);
    if (edited.problem !== undefined) {
      // Said at once: a table from the last document that parsed would be stale.
      setPreview({ text, refusal: { summary: edited.problem, problems: [] } });
      return;
    }
    const timer = setTimeout(async () => {
      try {
        const result = await applicationsApi.previewTargetVariables({
          orgId,
          appGroupId,
          applicationId,
          replaceTargetVariablesRequestModel: edited.document,
        });
        if (id === latestPreview.current) setPreview({ text, table: previewTable(result) });
      } catch (err) {
        const refused = refusalProblems(await responseDetail(err), await refusalCauses(err));
        if (id === latestPreview.current) setPreview({ text, refusal: refused });
      }
    }, PREVIEW_DELAY_MS);
    return () => clearTimeout(timer);
  }, [text, orgId, appGroupId, applicationId]);

  const savedText = useMemo(() => (saved ? editorText(saved) : undefined), [saved]);
  const dirty = text !== undefined && text !== savedText;
  useUnsavedChangesGuard(dirty);

  const dimensions = dimensionGroup?.config?.dimensions;
  const schema = useMemo(() => targetVariablesSchema(dimensions), [dimensions]);
  const stranded = useMemo(
    () => (saved && dimensions ? strandedEntries(saved.variables, dimensions) : []),
    [saved, dimensions],
  );

  const handleChange = (value: string) => {
    setText(value);
    setJustSaved(false);
  };

  const handleSave = async () => {
    const edited = readEditedDocument(text);
    if (edited.problem !== undefined) {
      setRefusal({ summary: edited.problem, problems: [] });
      return;
    }
    setSaving(true);
    try {
      const response = await applicationsApi.replaceTargetVariablesRaw({
        orgId,
        appGroupId,
        applicationId,
        ifMatch: etag ?? undefined,
        replaceTargetVariablesRequestModel: edited.document,
      });
      const result = await response.value();
      setEtag(response.raw.headers.get('ETag'));
      // What the API answers is what was stored, defaults filled in, so that
      // is what the editor shows from here on.
      setSaved(result);
      setText(editorText(result));
      setRefusal(undefined);
      setJustSaved(true);
    } catch (err) {
      if (responseStatus(err) === 412) {
        setRefusal(undefined);
        setConflict(true);
        return;
      }
      setRefusal(refusalProblems(await responseDetail(err), await refusalCauses(err)));
    } finally {
      setSaving(false);
    }
  };

  const handleDiscard = () => {
    if (!window.confirm('Discard your unsaved changes to the target variables?')) return;
    setText(savedText);
    setRefusal(undefined);
  };

  if (loadError) {
    return (
      <div className="rounded-panel border border-err-border bg-err-bg px-4 py-3 text-ui text-err-text" role="alert">
        Could not load the target variables. {loadError}
      </div>
    );
  }
  if (text === undefined) {
    return <div className="py-8 text-center text-ui text-muted">Loading…</div>;
  }

  return (
    // Two columns: the editor, and beside it what the document means: every
    // valid combination's values, as the document being edited gives them.
    <div className="grid flex-1 gap-5 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
      <section className="flex min-w-0 flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-ui-lg font-semibold text-ink">Target variables</h2>
          <span className="flex-1" />
          {dirty && <span className="text-ui text-accent-text">Unsaved changes</span>}
          {!dirty && justSaved && <span className="text-ui text-ok-text">Saved</span>}
          <Button variant="secondary" onClick={handleDiscard} disabled={!dirty || saving}>
            Discard
          </Button>
          <Button onClick={handleSave} disabled={!dirty} isLoading={saving}>
            Save
          </Button>
        </div>

        {conflict && <ConflictBanner what="application's target variables" onLoadTheirs={loadTheirVersion} />}
        {refusal && (
          <div className="rounded-panel border border-err-border bg-err-bg px-4 py-3 text-ui text-err-text" role="alert">
            <p className="font-medium">{refusal.summary}</p>
            {refusal.problems.length > 0 && (
              <ul className="mt-2 list-disc space-y-1 pl-5 break-words">
                {refusal.problems.map((problem, i) => (
                  <li key={i}>{problem}</li>
                ))}
              </ul>
            )}
          </div>
        )}

        <div className="h-[calc(100vh-20rem)] min-h-[320px]">
          <JsonYamlEditor value={text} onChange={handleChange} schema={schema} />
        </div>
      </section>

      <aside className="flex min-w-0 flex-col gap-4">
        {stranded.length > 0 && <StrandedEntries entries={stranded} />}

        <ValuesPreview preview={preview} stale={preview !== undefined && preview.text !== text} />

        <div className="rounded-panel border border-line bg-panel px-4 py-3 text-ui text-dim">
          <p>
            Steps read a target variable as <code className="font-mono text-ink">{'{{ vars.NAME }}'}</code>. Each entry
            names the deploy targets it applies to by listing values for some dimensions; a dimension it leaves out
            matches anything, so an entry naming none is the default.
          </p>
          <p className="mt-2">
            For a deploy target, the entry with the highest priority applies (0-99, default 50), and among those the one
            naming the most dimensions. Saving replaces every target variable with this document.
          </p>
        </div>
      </aside>
    </div>
  );
}

/**
 * Every valid combination's value for every target variable, as the document
 * being edited gives them; a secret-valued one gives the secret and the scope
 * it is found at, never a value. A document that does not validate shows
 * why instead, unless the only problems are ties, secrets no scope holds and
 * step sequence breaks, which the table is still shown with.
 */
function ValuesPreview({ preview, stale }: { preview: Preview | undefined; stale: boolean }) {
  const table = preview?.table;
  const problems = table?.problems ?? [];
  return (
    <section className="flex min-w-0 flex-col gap-2" aria-busy={stale || preview === undefined}>
      <div className="flex items-center gap-2">
        <h3 className="text-ui font-semibold text-ink">Values per deploy target</h3>
        <span className="flex-1" />
        {(stale || preview === undefined) && <span className="text-ui-2xs text-muted">Updating…</span>}
      </div>

      {preview?.refusal && (
        <div className="rounded-panel border border-err-border bg-err-bg px-4 py-3 text-ui text-err-text" role="status">
          <p className="font-medium">{preview.refusal.summary}</p>
          {preview.refusal.problems.length > 0 && <ProblemList problems={preview.refusal.problems} />}
        </div>
      )}

      {problems.length > 0 && (
        <div className="rounded-panel border border-err-border bg-err-bg px-4 py-3 text-ui text-err-text" role="status">
          <p className="font-medium">This document would not be saved.</p>
          <ProblemList problems={problems} />
        </div>
      )}

      {table && table.rows.length > 0 && (
        <div className={`overflow-x-auto rounded-panel border border-line bg-panel ${stale ? 'opacity-60' : ''}`}>
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="bg-head">
                {table.dimensions.map((dimension) => (
                  <PreviewTh key={`d:${dimension}`}>{dimension}</PreviewTh>
                ))}
                {table.variables.map((variable, i) => (
                  <PreviewTh key={`v:${i}`} variable>
                    {variable}
                  </PreviewTh>
                ))}
              </tr>
            </thead>
            <tbody>
              {table.rows.map((row, r) => (
                <tr key={r} className="border-b border-line-soft last:border-b-0 hover:bg-row-alt">
                  {row.dimensions.map((value, i) => (
                    <td key={`d:${i}`} className="px-3 py-1.5 whitespace-nowrap text-dim">
                      {value}
                    </td>
                  ))}
                  {row.cells.map((cell, i) => (
                    <PreviewTd key={`v:${i}`} cell={cell} />
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {table && table.rows.length === 0 && problems.length === 0 && (
        <p className="text-ui text-muted">The dimension group permits no deploy targets, so there is nothing to show.</p>
      )}
    </section>
  );
}

function ProblemList({ problems }: { problems: string[] }) {
  return (
    <ul className="mt-2 list-disc space-y-1 pl-5 break-words">
      {problems.map((problem, i) => (
        <li key={i}>{problem}</li>
      ))}
    </ul>
  );
}

function PreviewTh({ children, variable = false }: { children: React.ReactNode; variable?: boolean }) {
  return (
    <th
      className={`border-b border-line-soft px-3 py-2 text-left font-mono text-ui-2xs font-normal whitespace-nowrap ${
        variable ? 'text-ink' : 'uppercase text-muted'
      }`}
    >
      {children}
    </th>
  );
}

const cellStyle: Record<PreviewCell['kind'], string> = {
  value: 'font-mono text-ink',
  secret: 'font-mono text-ink',
  unpinnable: 'bg-err-bg text-err-text font-mono font-medium',
  none: 'bg-accent-bg text-accent-text italic',
  tie: 'bg-err-bg text-err-text font-medium',
};

function PreviewTd({ cell }: { cell: PreviewCell }) {
  return (
    <td className={`px-3 py-1.5 whitespace-nowrap ${cellStyle[cell.kind]}`} title={cell.title}>
      {cell.kind === 'value' && cell.text === '' ? (
        <span className="text-muted">""</span>
      ) : cell.kind === 'secret' || cell.kind === 'unpinnable' ? (
        <>
          <span className={cell.kind === 'secret' ? 'text-dim' : undefined}>→ </span>
          {cell.text}
        </>
      ) : (
        cell.text
      )}
    </td>
  );
}

function StrandedEntries({ entries }: { entries: ReturnType<typeof strandedEntries> }) {
  return (
    <div className="rounded-panel border border-accent-border bg-accent-bg px-4 py-3 text-ui text-accent-text" role="status">
      <p className="font-medium">
        {entries.length === 1 ? 'An entry names' : `${entries.length} entries name`} what the dimension group no longer
        declares
      </p>
      <p className="mt-1">
        They match no deploy target, and the document cannot be saved until they are changed or removed.
      </p>
      <ul className="mt-2 space-y-1">
        {entries.map((entry) => (
          <li key={`${entry.variable}/${entry.entry}`}>
            <span className="font-mono">{entry.variable}</span>, entry {entry.entry} (
            <span className="font-mono">
              {entry.secret !== undefined ? `secret ${entry.secret}` : JSON.stringify(entry.value)}
            </span>
            ): {entry.gone.join(', ')} gone
          </li>
        ))}
      </ul>
    </div>
  );
}

/** The causes the API lists when a request does not fit its schema at all. */
async function refusalCauses(err: unknown): Promise<RefusalCause[]> {
  if (!(err instanceof ResponseError)) return [];
  try {
    const body = await err.response.clone().json();
    return Array.isArray(body?.errors) ? body.errors : [];
  } catch {
    return [];
  }
}
