import { useState, useEffect, FormEvent, useRef } from 'react';
import { useParams, useNavigate, useLocation, Link } from 'react-router-dom';
import { dimensionGroupsApi } from '../api/config';
import { responseDetail, responseProblems, responseStatus } from '../api/responseStatus';
import { refusedAsChanged } from '../api/listDelete';
import { ConflictBanner } from '../components/ConflictBanner';
import { variableNameProblem } from '../app/variableNames';
import { targetKey } from '../app/deployTargets';
import { appliesRuleProblem, changeRuleType, dimensionsAnAppliesRuleCanBeAbout } from '../app/appliesRules';
import {
  DIMENSION_TYPES,
  ROTATION_MODES,
  rotationModeOf,
  withRotationMode,
  type RotationMode,
  conditionDimensions,
  dimensionTypeOf,
  dimensionTypeProblem,
  dimensionValuesProblem,
  withDimensionType,
  withoutDimension,
  withNewDimensions,
  type DimensionType,
  type NewDimension,
} from '../app/dimensionTypes';
import type {
  DimensionGroupListResponseModel,
  DimensionGroupValidCombinationsResponseModel,
  DimensionConfig,
  DimensionRule,
  DimensionRuleRuleTypeEnum
} from '../generated/src/models';
import { Button } from '../components/UI/Button';
import { Card } from '../components/UI/Card';
import { Input } from '../components/UI/Input';
import { Table, Thead, Tbody, Tr, Th, Td, useSortedRows } from '../components/UI/Table';
import { FormSection } from '../components/UI/FormSection';
import { FormField } from '../components/UI/FormField';
import { ItemCard } from '../components/UI/ItemCard';
import { Tag } from '../components/UI/Tag';
import { AutocompleteInput, DimensionKeySelect, ValueTags } from '../components/DimensionValueInputs';
import { useOrganization } from '../org/OrganizationContext';
import { ValueChip, VALUE_COLORS, asValueColor, valueColorDotClass, valueColorTextClass } from '../components/UI/ValueChip';

/**
 * The swatch picker for one dimension value.
 *
 * The colour belongs to the dimension group rather than to the person looking
 * at it, so this edits shared state: whoever opens the deploy matrix next sees
 * the choice. Values arrive with a colour already suggested by the backend, so
 * this is for overriding a suggestion, not for filling a blank.
 */
function ValueColorPicker({
  value,
  color,
  onChange,
}: {
  value: string;
  color: string | undefined;
  onChange: (color: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onClickAway = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    };
    const onEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onClickAway);
    document.addEventListener('keydown', onEscape);
    return () => {
      document.removeEventListener('mousedown', onClickAway);
      document.removeEventListener('keydown', onEscape);
    };
  }, [open]);

  return (
    <div className="relative" ref={ref}>
      <button
        type="button"
        onClick={() => setOpen(!open)}
        className="hover:brightness-95"
        aria-label={`Color of ${value}`}
        aria-expanded={open}
      >
        {/* The same chip the value is drawn as everywhere else, so that
            choosing its colour here shows what it will look like there. It
            used to be hand-rolled, and had drifted half a pixel off the type
            scale. */}
        <Tag color={valueColorTextClass(color)} className="gap-1.5">
          <span className={`h-1.5 w-1.5 rounded-full ${valueColorDotClass(color)}`} aria-hidden />
          {value}
        </Tag>
      </button>

      {open && (
        <div className="absolute left-0 top-full z-20 mt-1 flex gap-1 rounded-ui-lg border border-line bg-panel p-1.5 shadow-menu">
          {VALUE_COLORS.map((swatch) => {
            const selected = asValueColor(color) === swatch;
            return (
              <button
                key={swatch}
                type="button"
                onClick={() => {
                  onChange(swatch);
                  setOpen(false);
                }}
                className={`flex h-5 w-5 items-center justify-center rounded-ui border ${
                  selected ? 'border-ink' : 'border-transparent hover:border-faintest'
                }`}
                aria-label={swatch}
                title={swatch}
              >
                <span className={`h-2.5 w-2.5 rounded-full ${valueColorDotClass(swatch)}`} />
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

interface FormData {
  name: string;
  description: string;
  config: DimensionConfig;
}

/**
 * How a rotating dimension picks a value when a deploy leaves it out: cycle
 * (the default) for canary-style slots, fill to bring every slot up to the
 * same version.
 */
function RotationModeSelect({ value, onChange }: { value: RotationMode; onChange: (mode: RotationMode) => void }) {
  return (
    <select
      aria-label="Rotation mode"
      value={value}
      title="Cycle takes the slot after the last one to succeed; fill takes the first slot not already running the version"
      onChange={(e) => onChange(e.target.value as RotationMode)}
      className="w-24 rounded-lg border-line px-2 py-2 text-ui focus:border-accent focus:ring-accent"
    >
      {ROTATION_MODES.map((mode) => (
        <option key={mode.value} value={mode.value}>
          {mode.label}
        </option>
      ))}
    </select>
  );
}

/**
 * A dimension's type. An existing dimension can change type too: the API
 * refuses the change while something is in its way, and the editor lists what.
 */
function DimensionTypeSelect({
  id,
  value,
  onChange,
}: {
  id?: string;
  value: DimensionType;
  onChange: (type: DimensionType) => void;
}) {
  return (
    <select
      id={id}
      aria-label="Dimension type"
      value={value}
      onChange={(e) => onChange(e.target.value as DimensionType)}
      className="w-28 rounded-lg border-line px-2 py-2 text-ui focus:border-accent focus:ring-accent disabled:bg-panel-2 disabled:text-muted"
    >
      {DIMENSION_TYPES.map((type) => (
        <option key={type.value} value={type.value}>
          {type.label}
        </option>
      ))}
    </select>
  );
}

/** Why an applies rule would be refused on save, shown beside the rule. */
function AppliesRuleProblem({ rule, dimensions }: { rule: DimensionRule; dimensions: Record<string, unknown> }) {
  const problem = appliesRuleProblem(rule, dimensions);
  return problem ? <p className="text-ui-sm text-err-text">{problem}</p> : null;
}

type ViewMode = 'list' | 'new' | 'edit' | 'combinations';

export default function DimensionGroups() {
  const { orgId, slug: orgSlug } = useOrganization();
  const { dimensionGroupId } = useParams<{ dimensionGroupId: string }>();
  const navigate = useNavigate();
  const location = useLocation();

  // Determine view mode from URL
  const getViewMode = (): ViewMode => {
    if (location.pathname.endsWith('/new')) return 'new';
    if (location.pathname.endsWith('/edit')) return 'edit';
    if (location.pathname.endsWith('/combinations')) return 'combinations';
    return 'list';
  };
  const viewMode = getViewMode();

  const [groups, setGroups] = useState<DimensionGroupListResponseModel[]>([]);
  const [loading, setLoading] = useState(true);
  const [formData, setFormData] = useState<FormData>({
    name: '',
    description: '',
    config: { dimensions: {}, rules: [] }
  });
  // Dimensions added with "Add dimension" and not saved yet. Each is a row
  // of its own, flagged until it is complete, and goes into the group on save.
  const [newDimensions, setNewDimensions] = useState<NewDimension[]>([]);
  // The group as it was loaded, when editing one: whose dimensions already
  // have a type that cannot be changed.
  const [savedConfig, setSavedConfig] = useState<DimensionConfig | undefined>();
  // Why the last save was refused, shown in the form rather than a dialog.
  const [formError, setFormError] = useState<string | null>(null);
  // The ETag of the group being edited, as loaded, sent back as If-Match so a
  // save never overwrites a change made since; and whether a save was refused
  // because of one.
  const [etag, setEtag] = useState<string | null>(null);
  const [conflict, setConflict] = useState(false);
  /** What the API listed as standing in the way of a save, one per line. */
  const [formProblems, setFormProblems] = useState<string[]>([]);
  const [combinations, setCombinations] = useState<DimensionGroupValidCombinationsResponseModel | null>(null);
  // The config of the group whose combinations are on screen, for value colors.
  const [selectedGroupConfig, setSelectedGroupConfig] = useState<DimensionConfig | null>(null);

  // The combinations table sorts by any dimension. The hook runs on every
  // render because hooks must, and copes with the columns arriving late.
  const combinationDimensions = (combinations?.dimensions as string[]) || [];
  // Which open dimensions apply to each combination, by the combination: the
  // table sorts, so their order in the response does not survive.
  const openDimensionsByCombination = new Map<string, string[]>(
    ((combinations?.combinations as Record<string, string>[]) || []).map((combination, i) => [
      targetKey(combination),
      combinations?.open_dimensions?.[i] ?? [],
    ]),
  );
  const { rows: sortedCombinations, sort: combinationSort } = useSortedRows(
    (combinations?.combinations as Record<string, string>[]) || [],
    combinationDimensions,
    (combination, dimension) => combination[dimension] ?? ''
  );

  useEffect(() => {
    setFormError(null);
    setNewDimensions([]);
    setSavedConfig(undefined);
    loadData();
  }, [orgId, viewMode, dimensionGroupId]);

  const loadData = async () => {
    if (!orgId) return;
    setLoading(true);
    try {
      if (viewMode === 'list') {
        const data = await dimensionGroupsApi.listDimensionGroups({ orgId });
        setGroups(data || []);
      } else if (viewMode === 'edit' && dimensionGroupId) {
        const response = await dimensionGroupsApi.getDimensionGroupRaw({ orgId, dimensionGroupId });
        const detail = await response.value();
        setEtag(response.raw.headers.get('ETag'));
        setConflict(false);
        setFormData({
          name: detail.name,
          description: detail.description || '',
          config: detail.config
        });
        setSavedConfig(detail.config);
      } else if (viewMode === 'combinations' && dimensionGroupId) {
        // The group itself as well as its combinations: the combinations
        // endpoint returns values but not their colors, which live on the
        // group's config.
        const [data, detail] = await Promise.all([
          dimensionGroupsApi.getAllValidCombinations({ orgId, dimensionGroupId }),
          dimensionGroupsApi.getDimensionGroup({ orgId, dimensionGroupId }),
        ]);
        setCombinations(data);
        setSelectedGroupConfig(detail.config);
      } else if (viewMode === 'new') {
        setFormData({ name: '', description: '', config: { dimensions: {}, rules: [] } });
      }
    } catch (error) {
      alert('Failed to load data: ' + (error as Error).message);
    } finally {
      setLoading(false);
    }
  };

  const loadGroups = async () => {
    if (!orgId) return;
    try {
      const data = await dimensionGroupsApi.listDimensionGroups({ orgId });
      setGroups(data || []);
    } catch (error) {
      alert('Failed to load dimension groups: ' + (error as Error).message);
    }
  };

  // The group with its finished new dimensions in, which rules can already
  // name, and what each new row still needs.
  const { config: editedConfig, problems: newDimensionProblems } = withNewDimensions(formData.config, newDimensions);

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (!orgId) return;
    setFormProblems([]);

    if (newDimensionProblems.some(Boolean)) {
      // Each unfinished row already says what it is missing.
      setFormError('Finish or remove the new dimensions below before saving.');
      return;
    }
    const finalFormData = { ...formData, config: editedConfig };

    // The API refuses these too, but saying so here names the fix without a
    // round trip.
    const nameProblem = variableNameProblem('dimension', Object.keys(finalFormData.config.dimensions));
    if (nameProblem) {
      setFormError(nameProblem);
      return;
    }
    const ruleProblem = (finalFormData.config.rules ?? [])
      .map((rule, index) => {
        const problem = appliesRuleProblem(rule, finalFormData.config.dimensions);
        return problem && `Rule ${index + 1}: ${problem}`;
      })
      .find(Boolean);
    if (ruleProblem) {
      setFormError(ruleProblem);
      return;
    }
    const typeProblem = dimensionTypeProblem(finalFormData.config, savedConfig);
    if (typeProblem) {
      setFormError(typeProblem);
      return;
    }
    setFormError(null);

    try {
      if (viewMode === 'edit' && dimensionGroupId) {
        await dimensionGroupsApi.updateDimensionGroup({
          orgId,
          dimensionGroupId,
          ifMatch: etag ?? undefined,
          updateDimensionGroupRequestModel: finalFormData
        });
      } else {
        await dimensionGroupsApi.createDimensionGroup({
          orgId,
          createDimensionGroupRequestModel: finalFormData
        });
      }
      navigate(`/orgs/${orgSlug}/dimension-groups`);
    } catch (error) {
      if (responseStatus(error) === 412) {
        setConflict(true);
        return;
      }
      // The API says why it refused, such as a color outside the palette.
      // Changing a dimension's type is refused with everything in its way,
      // such as target variable entries naming its values, listed one by one.
      setFormError(`Could not save the dimension group: ${await responseDetail(error)}`);
      setFormProblems(await responseProblems(error));
    }
  };

  const handleDelete = async (group: DimensionGroupListResponseModel) => {
    if (!confirm('Are you sure you want to delete this dimension group?')) return;
    if (!orgId) return;
    try {
      // Delete the group as this list shows it, not whatever is stored now.
      await dimensionGroupsApi.deleteDimensionGroup({ orgId, dimensionGroupId: group.id, ifMatch: group.etag });
      loadGroups();
    } catch (error) {
      if (refusedAsChanged(error, group.name, loadGroups)) return;
      // A group applications are on is refused, naming them.
      alert('Failed to delete dimension group: ' + (await responseDetail(error)));
    }
  };

  const updateDimensions = (key: string, value: string) => {
    const newDimensions = { ...formData.config.dimensions };
    if (value) {
      newDimensions[key] = value.split(',').map(v => v.trim());
    } else {
      delete newDimensions[key];
    }
    setFormData({
      ...formData,
      config: { ...formData.config, dimensions: newDimensions }
    });
  };

  const setValueColor = (dimension: string, value: string, color: string) => {
    const valueColors = { ...(formData.config.value_colors || {}) };
    valueColors[dimension] = { ...(valueColors[dimension] || {}), [value]: color };
    setFormData({
      ...formData,
      config: { ...formData.config, value_colors: valueColors },
    });
  };

  const removeDimension = (key: string) => {
    setFormData({ ...formData, config: withoutDimension(formData.config, key) });
  };

  const setDimensionType = (key: string, type: DimensionType) => {
    setFormData({ ...formData, config: withDimensionType(formData.config, key, type) });
  };

  const updateNewDimension = (index: number, updates: Partial<NewDimension>) => {
    // The row says what it still needs, so a refusal about it is stale now.
    setFormError(null);
    setNewDimensions(newDimensions.map((row, i) => (i === index ? { ...row, ...updates } : row)));
  };

  const addRule = () => {
    const newRules = [...(formData.config.rules || [])];
    newRules.push({
      rule_type: 'restrict',
      priority: newRules.length + 1,
      when: {},
      then: {}
    });
    setFormData({
      ...formData,
      config: { ...formData.config, rules: newRules }
    });
  };

  const updateRule = (index: number, field: keyof DimensionRule, value: any) => {
    const newRules = [...(formData.config.rules || [])];
    newRules[index] = { ...newRules[index], [field]: value };
    setFormData({
      ...formData,
      config: { ...formData.config, rules: newRules }
    });
  };

  const updateRuleType = (index: number, type: DimensionRuleRuleTypeEnum) => {
    const newRules = [...(formData.config.rules || [])];
    newRules[index] = changeRuleType(newRules[index], type);
    setFormData({
      ...formData,
      config: { ...formData.config, rules: newRules }
    });
  };

  const updateRuleCondition = (index: number, type: 'when' | 'then', key: string, value: string) => {
    const newRules = [...(formData.config.rules || [])];
    const condition: { [key: string]: Array<string> | null } = { ...newRules[index][type] };
    if (value) {
      // Parse comma-separated values into array
      condition[key] = value.split(',').map(v => v.trim());
    } else {
      delete condition[key];
    }
    newRules[index] = { ...newRules[index], [type]: condition };
    setFormData({
      ...formData,
      config: { ...formData.config, rules: newRules }
    });
  };

  // Add a single value to a rule condition
  const addRuleConditionValue = (index: number, type: 'when' | 'then', key: string, value: string) => {
    const newRules = [...(formData.config.rules || [])];
    const condition: { [key: string]: Array<string> | null } = { ...newRules[index][type] };
    const currentValues = condition[key] || [];
    if (!currentValues.includes(value)) {
      condition[key] = [...currentValues, value];
    }
    newRules[index] = { ...newRules[index], [type]: condition };
    setFormData({
      ...formData,
      config: { ...formData.config, rules: newRules }
    });
  };

  // Remove a single value from a rule condition
  const removeRuleConditionValue = (index: number, type: 'when' | 'then', key: string, value: string) => {
    const newRules = [...(formData.config.rules || [])];
    const condition: { [key: string]: Array<string> | null } = { ...newRules[index][type] };
    const currentValues = condition[key] || [];
    const newValues = currentValues.filter(v => v !== value);
    if (newValues.length === 0) {
      delete condition[key];
    } else {
      condition[key] = newValues;
    }
    newRules[index] = { ...newRules[index], [type]: condition };
    setFormData({
      ...formData,
      config: { ...formData.config, rules: newRules }
    });
  };

  // Add a new dimension key to a rule condition
  const addRuleConditionKey = (index: number, type: 'when' | 'then', key: string) => {
    if (!key) return;
    const newRules = [...(formData.config.rules || [])];
    const condition: { [key: string]: Array<string> | null } = { ...newRules[index][type] };
    if (!(key in condition)) {
      condition[key] = [];
    }
    newRules[index] = { ...newRules[index], [type]: condition };
    setFormData({
      ...formData,
      config: { ...formData.config, rules: newRules }
    });
  };

  // Remove a dimension key from a rule condition
  const removeRuleConditionKey = (index: number, type: 'when' | 'then', key: string) => {
    const newRules = [...(formData.config.rules || [])];
    const condition: { [key: string]: Array<string> | null } = { ...newRules[index][type] };
    delete condition[key];
    newRules[index] = { ...newRules[index], [type]: condition };
    setFormData({
      ...formData,
      config: { ...formData.config, rules: newRules }
    });
  };

  // Get available dimension names
  const dimensionNames = Object.keys(editedConfig.dimensions);
  // A rule's when and then cannot name an open dimension's values.
  const ruleConditionNames = conditionDimensions(editedConfig);

  // Get values for a specific dimension
  const getDimensionValues = (dimName: string): string[] => {
    return editedConfig.dimensions[dimName] || [];
  };

  const removeRule = (index: number) => {
    const newRules = [...(formData.config.rules || [])];
    newRules.splice(index, 1);
    // Reorder priorities
    newRules.forEach((rule, idx) => {
      rule.priority = idx + 1;
    });
    setFormData({
      ...formData,
      config: { ...formData.config, rules: newRules }
    });
  };

  const moveRule = (index: number, direction: 'up' | 'down') => {
    const newRules = [...(formData.config.rules || [])];
    const newIndex = direction === 'up' ? index - 1 : index + 1;
    if (newIndex < 0 || newIndex >= newRules.length) return;

    [newRules[index], newRules[newIndex]] = [newRules[newIndex], newRules[index]];

    // Update priorities
    newRules.forEach((rule, idx) => {
      rule.priority = idx + 1;
    });

    setFormData({
      ...formData,
      config: { ...formData.config, rules: newRules }
    });
  };

  if (loading) {
    return <div className="text-center py-8 text-muted">Loading...</div>;
  }

  const basePath = `/orgs/${orgSlug}/dimension-groups`;

  return (
    <div>
      {(viewMode === 'edit' || viewMode === 'new' || viewMode === 'combinations') && (
        <div className="mb-4">
          <Link
            to={basePath}
            className="text-accent-text hover:text-accent-text text-ui font-medium"
          >
            ← Back to Dimension Groups
          </Link>
        </div>
      )}

      <div className="flex justify-between items-center mb-6">
        <div>
          <h1 className="text-title font-semibold text-ink">
            {viewMode === 'new' && 'New Dimension Group'}
            {viewMode === 'edit' && 'Edit Dimension Group'}
            {viewMode === 'combinations' && 'Valid Combinations'}
            {viewMode === 'list' && 'Dimension Groups'}
          </h1>
          {viewMode === 'list' && (
            <p className="text-muted mt-1">Manage dimension groups and their rules.</p>
          )}
        </div>
        {viewMode === 'list' && (
          <Button onClick={() => navigate(`${basePath}/new`)}>
            New Dimension Group
          </Button>
        )}
      </div>

      {(viewMode === 'new' || viewMode === 'edit') && (
        <Card className="mb-6">
          <form onSubmit={handleSubmit} className="space-y-6">
            {conflict && <ConflictBanner what="dimension group" onLoadTheirs={() => void loadData()} />}
            {formError && (
              <div role="alert" className="rounded-lg bg-err-bg border border-err-border p-4">
                <p className="text-ui text-err-text">{formError}</p>
                {formProblems.length > 0 && (
                  <ul className="mt-2 list-disc space-y-0.5 pl-5 text-ui-sm text-err-text">
                    {formProblems.map((problem) => (
                      <li key={problem}>{problem}</li>
                    ))}
                  </ul>
                )}
              </div>
            )}
            <div className="grid grid-cols-1 gap-6 sm:grid-cols-2">
              <Input
                label="Name"
                type="text"
                value={formData.name}
                onChange={(e) => setFormData({ ...formData, name: e.target.value })}
                required
                placeholder="e.g. Region & Environment"
              />
              <Input
                label="Description"
                type="text"
                value={formData.description}
                onChange={(e) => setFormData({ ...formData, description: e.target.value })}
                required
                placeholder="Short description of this group"
              />
            </div>

            <div>
              <label className="block text-ui font-medium text-dim mb-2">Dimensions</label>
              <div className="space-y-2">
                {Object.entries(formData.config.dimensions).map(([key, values]) => (
                  <div key={key} className="space-y-1.5">
                    <div className="flex gap-2">
                      <span className="w-1/3 self-center truncate px-1 font-mono text-ui font-medium text-ink" title={key}>
                        {key}
                      </span>
                      <DimensionTypeSelect
                        value={dimensionTypeOf(formData.config, key)}
                        onChange={(type) => setDimensionType(key, type)}
                      />
                      {dimensionTypeOf(formData.config, key) === 'rotating' && (
                        <RotationModeSelect
                          value={rotationModeOf(formData.config, key)}
                          onChange={(mode) =>
                            setFormData({ ...formData, config: withRotationMode(formData.config, key, mode) })
                          }
                        />
                      )}
                      {dimensionTypeOf(formData.config, key) === 'open' ? (
                        <p className="flex-1 self-center px-3 text-ui-sm text-muted">
                          No values: each deploy names one, such as a branch.
                        </p>
                      ) : (
                        <input
                          type="text"
                          value={Array.isArray(values) ? values.join(', ') : ''}
                          onChange={(e) => updateDimensions(key, e.target.value)}
                          className="flex-1 rounded-lg border-line px-3 py-2 text-ui focus:border-accent focus:ring-accent"
                          placeholder="value1, value2, value3"
                        />
                      )}
                      <Button
                        type="button"
                        variant="danger"
                        size="sm"
                        onClick={() => removeDimension(key)}
                      >
                        Remove
                      </Button>
                    </div>
                    {/* A name saved before the rule was enforced. It cannot be
                        renamed in place, so the fix is to add it again. */}
                    {variableNameProblem('dimension', key) && (
                      <p className="text-ui-sm text-err-text">
                        {variableNameProblem('dimension', key)} Remove this dimension and add it again under the new
                        name; every deploy of an application using this group fails until then.
                      </p>
                    )}
                    {dimensionTypeOf(formData.config, key) !== 'open' &&
                      dimensionValuesProblem(key, Array.isArray(values) ? values : []) && (
                        <p className="text-ui-sm text-err-text">
                          {dimensionValuesProblem(key, Array.isArray(values) ? values : [])}
                        </p>
                      )}
                    {/* One swatch per value, shown the way a deploy target is
                        shown elsewhere so the choice is made against what it
                        will actually look like. */}
                    {Array.isArray(values) && values.length > 0 && (
                      <div className="flex flex-wrap items-center gap-1.5 pl-[calc(33.333%+0.5rem)]">
                        {values.map((value) => (
                          <ValueColorPicker
                            key={value}
                            value={value}
                            color={formData.config.value_colors?.[key]?.[value]}
                            onChange={(color) => setValueColor(key, value, color)}
                          />
                        ))}
                      </div>
                    )}
                  </div>
                ))}
                {newDimensions.map((row, index) => {
                  const problem = newDimensionProblems[index];
                  const problemId = `new-dimension-${index}-problem`;
                  return (
                    <div key={index} className="space-y-1.5">
                      <div className="flex gap-2">
                        <input
                          type="text"
                          value={row.name}
                          onChange={(e) => updateNewDimension(index, { name: e.target.value })}
                          aria-label="New dimension name"
                          aria-invalid={problem !== undefined}
                          aria-describedby={problemId}
                          autoFocus={index === newDimensions.length - 1 && row.name === ''}
                          className={`w-1/3 rounded-lg px-3 py-2 text-ui focus:ring-accent ${
                            problem ? 'border-err-border focus:border-err-border' : 'border-line focus:border-accent'
                          }`}
                          placeholder="Dimension name"
                        />
                        <DimensionTypeSelect value={row.type} onChange={(type) => updateNewDimension(index, { type })} />
                        {row.type === 'open' ? (
                          <p className="flex-1 self-center px-3 text-ui-sm text-muted">
                            No values: each deploy names one, such as a branch.
                          </p>
                        ) : (
                          <input
                            type="text"
                            value={row.values}
                            onChange={(e) => updateNewDimension(index, { values: e.target.value })}
                            aria-label={`Values of ${row.name || 'the new dimension'}`}
                            className="flex-1 rounded-lg border-line px-3 py-2 text-ui focus:border-accent focus:ring-accent"
                            placeholder="value1, value2, value3"
                          />
                        )}
                        <Button
                          type="button"
                          variant="danger"
                          size="sm"
                          onClick={() => setNewDimensions(newDimensions.filter((_, i) => i !== index))}
                        >
                          Remove
                        </Button>
                      </div>
                      {problem && (
                        <p id={problemId} className="text-ui-sm text-err-text">
                          {problem}
                        </p>
                      )}
                    </div>
                  );
                })}
                {Object.keys(formData.config.dimensions).length === 0 && newDimensions.length === 0 && (
                  <p className="text-ui text-muted italic">No dimensions yet. Click "Add dimension" to create one.</p>
                )}
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  onClick={() => setNewDimensions([...newDimensions, { name: '', type: 'fixed', values: '' }])}
                >
                  Add dimension
                </Button>
              </div>
            </div>

            {/* Rules Section */}
            <FormSection
              label="Rules"
              action={
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  onClick={addRule}
                >
                  Add Rule
                </Button>
              }
            >
              <div className="space-y-4">
                {formData.config.rules && formData.config.rules.length > 0 ? (
                  formData.config.rules.map((rule, index) => (
                    <ItemCard key={index}>
                      <div className="flex items-center justify-between mb-3">
                        <span className="text-ui font-semibold text-dim">
                          Rule {index + 1} (Priority: {rule.priority})
                        </span>
                        <div className="flex gap-2">
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            onClick={() => moveRule(index, 'up')}
                            disabled={index === 0}
                          >
                            ↑
                          </Button>
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            onClick={() => moveRule(index, 'down')}
                            disabled={index === formData.config.rules!.length - 1}
                          >
                            ↓
                          </Button>
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="text-err-text hover:bg-err-bg"
                            onClick={() => removeRule(index)}
                          >
                            Remove
                          </Button>
                        </div>
                      </div>

                      <div className="space-y-3">
                        {/* Rule Type */}
                        <FormField label="Type">
                          <select
                            value={rule.rule_type}
                            onChange={(e) => updateRuleType(index, e.target.value as DimensionRuleRuleTypeEnum)}
                            className="w-full rounded-lg border-line px-3 py-2 text-ui focus:border-accent focus:ring-accent"
                          >
                            <option value="restrict">Restrict</option>
                            <option value="forbid">Forbid</option>
                            <option value="applies">Applies</option>
                          </select>
                        </FormField>

                        {/* The dimension an applies rule is about */}
                        {rule.rule_type === 'applies' && (
                          <FormField
                            label="Dimension"
                            hint="Applies only to deploy targets that match the conditions below. Elsewhere a target has no value on it."
                          >
                            <DimensionKeySelect
                              value={rule.dimension ?? ''}
                              dimensions={dimensionsAnAppliesRuleCanBeAbout(rule, dimensionNames)}
                              onChange={(dim) => updateRule(index, 'dimension', dim)}
                              placeholder="Select the dimension that applies only here"
                            />
                          </FormField>
                        )}

                        {/* When Conditions */}
                        <FormField label="When (Conditions)" hint="Match when dimension has ANY of these values">
                          <div className="space-y-3">
                            {Object.entries(rule.when).map(([dimKey, values]) => (
                              <div key={dimKey} className="p-3 bg-panel-2 rounded-lg border border-line">
                                <div className="flex items-center justify-between mb-2">
                                  <span className="text-ui font-medium text-dim">{dimKey}</span>
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="ghost"
                                    className="text-err-text hover:bg-err-bg px-2 py-0"
                                    onClick={() => removeRuleConditionKey(index, 'when', dimKey)}
                                  >
                                    Remove
                                  </Button>
                                </div>
                                <ValueTags
                                  values={Array.isArray(values) ? values : []}
                                  colorOf={(val) => formData.config.value_colors?.[dimKey]?.[val]}
                                  onRemove={(val) => removeRuleConditionValue(index, 'when', dimKey, val)}
                                />
                                <AutocompleteInput
                                  placeholder="Type to add value..."
                                  suggestions={getDimensionValues(dimKey).filter(
                                    v => !Array.isArray(values) || !values.includes(v)
                                  )}
                                  onAdd={(val) => addRuleConditionValue(index, 'when', dimKey, val)}
                                />
                              </div>
                            ))}
                            {/* Add new dimension condition */}
                            <div className="flex gap-2 items-center">
                              <DimensionKeySelect
                                value=""
                                dimensions={ruleConditionNames.filter(d => !(d in rule.when) && d !== rule.dimension)}
                                onChange={(dim) => addRuleConditionKey(index, 'when', dim)}
                                placeholder="+ Add dimension condition"
                              />
                            </div>
                          </div>
                        </FormField>

                        {/* Then Constraints, which an applies rule does not have */}
                        {rule.rule_type !== 'applies' && (
                          <FormField
                            label="Then (Constraints)"
                            hint={rule.rule_type === 'restrict' ? 'Restrict to ONLY these values' : 'Forbid these values'}
                          >
                            <div className="space-y-3">
                              {Object.entries(rule.then ?? {}).map(([dimKey, values]) => (
                                <div key={dimKey} className="p-3 bg-panel-2 rounded-lg border border-line">
                                  <div className="flex items-center justify-between mb-2">
                                    <span className="text-ui font-medium text-dim">{dimKey}</span>
                                    <Button
                                      type="button"
                                      size="sm"
                                      variant="ghost"
                                      className="text-err-text hover:bg-err-bg px-2 py-0"
                                      onClick={() => removeRuleConditionKey(index, 'then', dimKey)}
                                    >
                                      Remove
                                    </Button>
                                  </div>
                                  <ValueTags
                                    values={Array.isArray(values) ? values : []}
                                    colorOf={(val) => formData.config.value_colors?.[dimKey]?.[val]}
                                    onRemove={(val) => removeRuleConditionValue(index, 'then', dimKey, val)}
                                  />
                                  <AutocompleteInput
                                    placeholder="Type to add value..."
                                    suggestions={getDimensionValues(dimKey).filter(
                                      v => !Array.isArray(values) || !values.includes(v)
                                    )}
                                    onAdd={(val) => addRuleConditionValue(index, 'then', dimKey, val)}
                                  />
                                </div>
                              ))}
                              {/* Add new dimension constraint */}
                              <div className="flex gap-2 items-center">
                                <DimensionKeySelect
                                  value=""
                                  dimensions={ruleConditionNames.filter(d => !(d in (rule.then ?? {})))}
                                  onChange={(dim) => addRuleConditionKey(index, 'then', dim)}
                                  placeholder="+ Add dimension constraint"
                                />
                              </div>
                            </div>
                          </FormField>
                        )}

                        <AppliesRuleProblem rule={rule} dimensions={editedConfig.dimensions} />
                      </div>
                    </ItemCard>
                  ))
                ) : (
                  <p className="text-ui text-muted italic">No rules defined. Click "Add Rule" to create one.</p>
                )}
              </div>
            </FormSection>

            <div className="flex justify-end gap-2">
              <Button variant="secondary" type="button" onClick={() => navigate(basePath)}>
                Cancel
              </Button>
              <Button type="submit">
                {viewMode === 'edit' ? 'Update Group' : 'Create Group'}
              </Button>
            </div>
          </form>
        </Card>
      )}

      {viewMode === 'combinations' && combinations && (
        <Card className="mb-6">
          <div className="flex justify-between items-center mb-4">
            <h3 className="text-ui-lg font-semibold text-ink">Valid Combinations (Total: {combinations.total})</h3>
          </div>
          <div className="max-h-96 overflow-auto">
            <Table>
              <Thead>
                <Tr>
                  {combinationDimensions.map((dim) => (
                    <Th key={dim} sort={combinationSort} column={dim}>{dim}</Th>
                  ))}
                </Tr>
              </Thead>
              <Tbody>
                {sortedCombinations.map((combo, idx) => (
                  <Tr key={idx}>
                    {/* The same chip the deploy matrix uses, so the colors
                        chosen above are checked against where they are read. */}
                    {combinationDimensions.map((dim) => (
                      <Td key={dim}>
                        {combo[dim] === undefined && openDimensionsByCombination.get(targetKey(combo))?.includes(dim) ? (
                          // An open dimension: a deploy names the value.
                          <span className="text-muted italic" title="open dimension: each deploy names a value">
                            any value
                          </span>
                        ) : combo[dim] === undefined ? (
                          // The dimension does not apply to this target.
                          <span className="text-faintest" title="does not apply">—</span>
                        ) : (
                          <ValueChip value={combo[dim]} color={selectedGroupConfig?.value_colors?.[dim]?.[combo[dim]]} />
                        )}
                      </Td>
                    ))}
                  </Tr>
                ))}
              </Tbody>
            </Table>
          </div>
        </Card>
      )}

      {viewMode === 'list' && (
        <Card noPadding>
          <Table>
            <Thead>
              <Tr>
                <Th>Name</Th>
                <Th>Description</Th>
                <Th>ID</Th>
                <Th align="right">Actions</Th>
              </Tr>
            </Thead>
            <Tbody>
              {groups.map((group) => (
                <Tr key={group.id}>
                  <Td className="font-medium text-ink">{group.name}</Td>
                  <Td className="text-muted">{group.description}</Td>
                  <Td className="font-mono text-ui-sm text-faint">{group.id}</Td>
                  <Td align="right">
                    <div className="flex justify-end space-x-2">
                      <Button
                        variant="secondary"
                        size="sm"
                        onClick={() => navigate(`${basePath}/${group.id}/combinations`)}
                      >
                        Combinations
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => navigate(`${basePath}/${group.id}/edit`)}
                      >
                        Edit
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        className="text-err-text hover:bg-err-bg"
                        onClick={() => handleDelete(group)}
                      >
                        Delete
                      </Button>
                    </div>
                  </Td>
                </Tr>
              ))}
              {groups.length === 0 && (
                <Tr>
                  <Td className="text-center text-muted py-8" colSpan={4} align="center">
                    No dimension groups found. Create one to get started.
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
