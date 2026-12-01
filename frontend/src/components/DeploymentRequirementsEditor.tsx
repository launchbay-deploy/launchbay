import { useState } from 'react';
import type {
  DimensionConfig,
  DeploymentRequirements,
  DeploymentRule,
  DeploymentRequirement,
  DeploymentRequirementTypeEnum,
  VersionRequirements,
} from '../generated/src/models';
import { applicationsApi } from '../api/config';
import { responseDetail } from '../api/responseStatus';
import {
  compatibilityKeyHint,
  compatibilityKeyOf,
  describePatternTry,
  matchableDimensions,
  type Match,
  newRequirement,
  patternOf,
  requirementTypes,
  withMatchDimension,
  withCompatibilityKey,
  withMatchValue,
  withoutMatchDimension,
  withoutMatchValue,
} from '../app/deploymentRules';
import { AutocompleteInput, DimensionKeySelect, ValueTags } from './DimensionValueInputs';
import { useOrganization } from '../org/OrganizationContext';
import { Button } from './UI/Button';
import { FormSection } from './UI/FormSection';
import { FormField } from './UI/FormField';
import { ItemCard } from './UI/ItemCard';

interface DeploymentRequirementsEditorProps {
  value: DeploymentRequirements | null | undefined;
  onChange: (value: DeploymentRequirements | undefined) => void;
  /** Why the last save refused each rule, by the rule's index. */
  ruleProblems?: Map<number, string[]>;
  /**
   * The config of the application's dimension group, whose dimensions and
   * values a deployment rule's match is picked from. Undefined while it loads.
   */
  dimensionGroupConfig?: DimensionConfig;
  /**
   * The application's version requirements as currently edited, so a
   * compatibility key that versions are not required to have can be pointed out.
   */
  versionRequirements?: VersionRequirements;
}

export default function DeploymentRequirementsEditor({
  value,
  onChange,
  ruleProblems,
  dimensionGroupConfig,
  versionRequirements,
}: DeploymentRequirementsEditorProps) {
  const requirements = value || {};

  const addRule = () => {
    const current = requirements.rules || [];
    onChange({
      ...requirements,
      rules: [
        ...current,
        {
          name: '',
          match: { dimensions: {} },
          requirements: [],
        },
      ],
    });
  };

  const updateRule = (index: number, updates: Partial<DeploymentRule>) => {
    const current = [...(requirements.rules || [])];
    current[index] = { ...current[index], ...updates };
    onChange({
      ...requirements,
      rules: current,
    });
  };

  const removeRule = (index: number) => {
    const current = [...(requirements.rules || [])];
    current.splice(index, 1);
    onChange({
      ...requirements,
      rules: current.length > 0 ? current : undefined,
    });
  };

  const updateMatch = (ruleIndex: number, edit: (match: Match) => Match) => {
    const rule = requirements.rules?.[ruleIndex];
    if (!rule) return;
    updateRule(ruleIndex, { match: { dimensions: edit(rule.match.dimensions) } });
  };

  const addRequirement = (ruleIndex: number) => {
    const rule = requirements.rules?.[ruleIndex];
    if (!rule) return;

    const newRequirements = [...(rule.requirements || [])];
    newRequirements.push(newRequirement('semver_release_only'));

    updateRule(ruleIndex, {
      requirements: newRequirements,
    });
  };

  const updateRequirement = (ruleIndex: number, reqIndex: number, updates: Partial<DeploymentRequirement>) => {
    const rule = requirements.rules?.[ruleIndex];
    if (!rule) return;

    const newRequirements = [...(rule.requirements || [])];
    newRequirements[reqIndex] = { ...newRequirements[reqIndex], ...updates };

    updateRule(ruleIndex, {
      requirements: newRequirements,
    });
  };

  const removeRequirement = (ruleIndex: number, reqIndex: number) => {
    const rule = requirements.rules?.[ruleIndex];
    if (!rule) return;

    const newRequirements = [...(rule.requirements || [])];
    newRequirements.splice(reqIndex, 1);

    updateRule(ruleIndex, {
      requirements: newRequirements.length > 0 ? newRequirements : null,
    });
  };

  return (
    <div className="space-y-6">
      <FormSection
        label="Deployment Rules"
        description="Define rules that control how and when versions can be deployed to specific dimension combinations."
        action={
          <Button variant="secondary" size="sm" onClick={addRule}>
            Add Rule
          </Button>
        }
      >
        <div className="space-y-4">
          {requirements.rules && requirements.rules.length > 0 ? (
            requirements.rules.map((rule, ruleIndex) => {
              const matchable = dimensionGroupConfig ? matchableDimensions(dimensionGroupConfig, rule.match.dimensions) : [];
              return (
                <ItemCard key={ruleIndex}>
                  <div className="space-y-4">
                    {/* Rule Header */}
                    <div className="flex items-center justify-between">
                      <span className="text-ui font-semibold text-dim">
                        Rule {ruleIndex + 1}
                      </span>
                      <Button
                        variant="ghost"
                        size="sm"
                        className="text-err-text hover:bg-err-bg"
                        onClick={() => removeRule(ruleIndex)}
                      >
                        Remove Rule
                      </Button>
                    </div>

                    {ruleProblems?.get(ruleIndex) && (
                      <ul role="alert" className="rounded-lg border border-err-border bg-err-bg px-3 py-2 text-ui-sm text-err-text">
                        {ruleProblems.get(ruleIndex)!.map((message) => (
                          <li key={message}>{message}</li>
                        ))}
                      </ul>
                    )}

                    {/* Rule Name */}
                    <FormField label="Name" hint="Refusals name the deployment rule by it">
                      <input
                        type="text"
                        required
                        value={rule.name || ''}
                        onChange={(e) => updateRule(ruleIndex, { name: e.target.value || undefined })}
                        placeholder="e.g., Production deployment restrictions"
                        className="w-full rounded-lg border-line px-3 py-2 text-ui focus:border-accent focus:ring-accent"
                      />
                    </FormField>

                    {/* Match Conditions */}
                    <div>
                      <div className="flex items-center justify-between mb-2">
                        <label className="block text-ui-sm font-medium text-muted">Match Dimensions</label>
                      </div>
                      <p className="text-ui-sm text-faint mb-2">
                        Specify which dimension values this rule applies to. Values within a dimension are OR'd, dimensions are AND'd.
                      </p>
                      <div className="space-y-3">
                        {Object.entries(rule.match.dimensions).map(([dimension, values]) => {
                          const picked = values ?? [];
                          return (
                            <div
                              key={dimension}
                              className={`p-3 bg-panel-2 rounded-lg border ${
                                picked.length === 0 ? 'border-err-border' : 'border-line'
                              }`}
                            >
                              <div className="flex items-center justify-between mb-2">
                                <span className="text-ui font-medium text-dim">{dimension}</span>
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  className="text-err-text hover:bg-err-bg px-2 py-0"
                                  aria-label={`Remove ${dimension} from rule ${ruleIndex + 1}`}
                                  onClick={() => updateMatch(ruleIndex, (m) => withoutMatchDimension(m, dimension))}
                                >
                                  Remove
                                </Button>
                              </div>
                              <ValueTags
                                values={picked}
                                colorOf={(v) => dimensionGroupConfig?.value_colors?.[dimension]?.[v]}
                                onRemove={(v) => updateMatch(ruleIndex, (m) => withoutMatchValue(m, dimension, v))}
                              />
                              <AutocompleteInput
                                placeholder="Type to add value..."
                                ariaLabel={`Add a value for ${dimension} to rule ${ruleIndex + 1}`}
                                onlySuggestions
                                suggestions={(dimensionGroupConfig?.dimensions[dimension] ?? []).filter((v) => !picked.includes(v))}
                                onAdd={(v) => updateMatch(ruleIndex, (m) => withMatchValue(m, dimension, v))}
                              />
                              {picked.length === 0 && (
                                <p className="mt-1 text-ui-sm text-err-text">
                                  Pick at least one value, or remove {dimension}: with none, the rule matches no deploy target.
                                </p>
                              )}
                            </div>
                          );
                        })}
                        {matchable.length > 0 && (
                          <DimensionKeySelect
                            value=""
                            dimensions={matchable}
                            onChange={(dimension) =>
                              dimension && updateMatch(ruleIndex, (m) => withMatchDimension(m, dimension))
                            }
                            placeholder="+ Add dimension"
                            ariaLabel={`Add a dimension to match in rule ${ruleIndex + 1}`}
                          />
                        )}
                      </div>
                    </div>

                    {/* Requirements */}
                    <div>
                      <div className="flex items-center justify-between mb-2">
                        <label className="block text-ui-sm font-medium text-muted">Requirements</label>
                        <Button variant="secondary" size="sm" onClick={() => addRequirement(ruleIndex)}>
                          Add Requirement
                        </Button>
                      </div>
                      <div className="space-y-2">
                        {rule.requirements && rule.requirements.length > 0 ? (
                          rule.requirements.map((req, reqIndex) => (
                            <div key={reqIndex} className="p-3 bg-panel border border-line rounded-lg space-y-3">
                              <div className="flex items-center gap-2">
                                <FormField label="Type" className="flex-1">
                                  <select
                                    value={req.type}
                                    onChange={(e) =>
                                      updateRequirement(ruleIndex, reqIndex, newRequirement(e.target.value as DeploymentRequirementTypeEnum))
                                    }
                                    className="w-full rounded-lg border-line px-3 py-2 text-ui focus:border-accent focus:ring-accent"
                                  >
                                    {requirementTypes.map(({ type, label }) => (
                                      <option key={type} value={type}>
                                        {label}
                                      </option>
                                    ))}
                                  </select>
                                </FormField>
                                <div className="pt-5">
                                  <Button
                                    variant="ghost"
                                    size="sm"
                                    className="text-err-text hover:bg-err-bg"
                                    onClick={() => removeRequirement(ruleIndex, reqIndex)}
                                  >
                                    Remove
                                  </Button>
                                </div>
                              </div>
                              {req.type === 'version_pattern' && (
                                <VersionPatternFields
                                  requirement={req}
                                  onChange={(pattern) => updateRequirement(ruleIndex, reqIndex, { config: { pattern } })}
                                />
                              )}
                              {req.type === 'no_downgrade' && (
                                <NoDowngradeFields
                                  requirement={req}
                                  versionRequirements={versionRequirements}
                                  onChange={(key) => updateRequirement(ruleIndex, reqIndex, withCompatibilityKey(key))}
                                />
                              )}
                            </div>
                          ))
                        ) : (
                          <p className="text-ui-sm text-faint italic">No requirements defined. Click "Add Requirement" to create one.</p>
                        )}
                      </div>
                    </div>
                  </div>
                </ItemCard>
              );
            })
          ) : (
            <p className="text-ui text-muted italic">No deployment rules defined. Click "Add Rule" to create one.</p>
          )}
        </div>
      </FormSection>
    </div>
  );
}

/**
 * The pattern of a version pattern requirement, and a box to try a version
 * against it before saving. The API judges the try, exactly as a deploy would
 * be judged: Go's regular expressions are not JavaScript's.
 */
function VersionPatternFields({
  requirement,
  onChange,
}: {
  requirement: DeploymentRequirement;
  onChange: (pattern: string) => void;
}) {
  const { orgId } = useOrganization();
  const pattern = patternOf(requirement);
  const [version, setVersion] = useState('');
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);

  const tryIt = async () => {
    if (!orgId) return;
    try {
      const res = await applicationsApi.tryVersionPattern({
        orgId,
        tryVersionPatternRequestModel: { pattern, version },
      });
      setResult(describePatternTry(version, res));
    } catch (err) {
      setResult({ ok: false, text: await responseDetail(err) });
    }
  };

  return (
    <div className="space-y-2">
      <FormField label="Pattern" hint="Go regular expression; must match the whole version, prefix included">
        <input
          type="text"
          value={pattern}
          onChange={(e) => {
            onChange(e.target.value);
            setResult(null);
          }}
          placeholder="\d{4}\.\d{2}\.\d{2}-release"
          className="w-full rounded-lg border-line px-3 py-2 font-mono text-ui focus:border-accent focus:ring-accent"
        />
      </FormField>
      <div className="flex items-center gap-2">
        <input
          type="text"
          value={version}
          onChange={(e) => {
            setVersion(e.target.value);
            setResult(null);
          }}
          aria-label="Version to try"
          placeholder="Try a version, e.g. 2026.10.16-release"
          className="flex-1 rounded-lg border-line px-3 py-2 font-mono text-ui focus:border-accent focus:ring-accent"
        />
        <Button variant="secondary" size="sm" onClick={() => void tryIt()} disabled={!pattern || !version}>
          Try
        </Button>
      </div>
      {result && (
        <p role="status" className={`text-ui-sm ${result.ok ? 'text-ok-text' : 'text-err-text'}`}>
          {result.text}
        </p>
      )}
    </div>
  );
}

/**
 * The optional compatibility key of a no_downgrade requirement, and a hint
 * when versions are not required to have it.
 */
function NoDowngradeFields({
  requirement,
  versionRequirements,
  onChange,
}: {
  requirement: DeploymentRequirement;
  versionRequirements?: VersionRequirements;
  onChange: (key: string) => void;
}) {
  const key = compatibilityKeyOf(requirement);
  const hint = compatibilityKeyHint(key, versionRequirements);

  return (
    <div className="space-y-2">
      <FormField
        label="Compatibility key"
        hint="Optional version metadata key. Without one, every downgrade is refused; with one, a downgrade is allowed when both versions have the same value for it."
      >
        <input
          type="text"
          value={key}
          onChange={(e) => onChange(e.target.value)}
          placeholder="migrationHash"
          className="w-full rounded-lg border-line px-3 py-2 font-mono text-ui focus:border-accent focus:ring-accent"
        />
      </FormField>
      {hint && <p className="text-ui-sm text-accent-text">{hint}</p>}
    </div>
  );
}
