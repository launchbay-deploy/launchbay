import type { VersionRequirements, VersionMetadataRequirement, ArtifactRequirement } from '../generated/src/models';
import { Button } from './UI/Button';
import { FormSection } from './UI/FormSection';
import { FormField } from './UI/FormField';
import { ItemCard } from './UI/ItemCard';

interface VersionRequirementsEditorProps {
  value: VersionRequirements | null | undefined;
  onChange: (value: VersionRequirements) => void;
}

export default function VersionRequirementsEditor({ value, onChange }: VersionRequirementsEditorProps) {
  const requirements = value || {};

  const addVersionType = () => {
    onChange({
      ...requirements,
      version_type: { type: 'semver' as const },
    });
  };

  const clearVersionType = () => {
    const { version_type, ...rest } = requirements;
    onChange(rest);
  };

  const updateVersionType = (field: 'type' | 'prefix', fieldValue: string) => {
    const currentVersionType = requirements.version_type || { type: 'semver' as const };
    onChange({
      ...requirements,
      version_type: {
        ...currentVersionType,
        [field]: fieldValue || undefined,
      },
    });
  };

  const addMetadataRequirement = () => {
    const current = requirements.version_metadata_requirements || [];
    onChange({
      ...requirements,
      version_metadata_requirements: [...current, { key: '', type: 'string' as const, optional: false }],
    });
  };

  const updateMetadataRequirement = (index: number, field: keyof VersionMetadataRequirement, fieldValue: any) => {
    const current = [...(requirements.version_metadata_requirements || [])];
    current[index] = { ...current[index], [field]: fieldValue };
    onChange({
      ...requirements,
      version_metadata_requirements: current,
    });
  };

  const removeMetadataRequirement = (index: number) => {
    const current = [...(requirements.version_metadata_requirements || [])];
    current.splice(index, 1);
    onChange({
      ...requirements,
      version_metadata_requirements: current.length > 0 ? current : undefined,
    });
  };

  const addArtifactRequirement = () => {
    const current = requirements.artifact_requirements || [];
    onChange({
      ...requirements,
      artifact_requirements: [...current, { name: '', optional: false }],
    });
  };

  const updateArtifactRequirement = (index: number, field: keyof ArtifactRequirement, fieldValue: any) => {
    const current = [...(requirements.artifact_requirements || [])];
    current[index] = { ...current[index], [field]: fieldValue };
    onChange({
      ...requirements,
      artifact_requirements: current,
    });
  };

  const removeArtifactRequirement = (index: number) => {
    const current = [...(requirements.artifact_requirements || [])];
    current.splice(index, 1);
    onChange({
      ...requirements,
      artifact_requirements: current.length > 0 ? current : undefined,
    });
  };

  return (
    <div className="space-y-6">
      {/* Version Type Section */}
      <FormSection
        label="Version Type"
        description="Configure how version strings should be formatted and validated."
        action={
          requirements.version_type ? (
            <Button
              variant="ghost"
              size="sm"
              className="text-err-text hover:bg-err-bg"
              onClick={clearVersionType}
            >
              Clear
            </Button>
          ) : (
            <Button variant="secondary" size="sm" onClick={addVersionType}>
              Add Version Type
            </Button>
          )
        }
      >
        {requirements.version_type ? (
          <ItemCard>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
              <FormField label="Type">
                <select
                  value={requirements.version_type.type || 'semver'}
                  onChange={(e) => updateVersionType('type', e.target.value)}
                  className="w-full rounded-lg border-line px-3 py-2 text-ui focus:border-accent focus:ring-accent"
                >
                  <option value="semver">Semantic Versioning (semver)</option>
                </select>
              </FormField>
              <FormField label="Prefix (optional)">
                <input
                  type="text"
                  value={requirements.version_type.prefix || ''}
                  onChange={(e) => updateVersionType('prefix', e.target.value)}
                  placeholder="e.g., v"
                  className="w-full rounded-lg border-line px-3 py-2 text-ui focus:border-accent focus:ring-accent"
                />
              </FormField>
            </div>
          </ItemCard>
        ) : (
          <p className="text-ui text-muted italic">No version type configured. Click "Add Version Type" to define one.</p>
        )}
      </FormSection>

      {/* Metadata Requirements Section */}
      <FormSection
        label="Metadata Requirements"
        description="Define required or optional metadata fields for versions."
        action={
          <Button variant="secondary" size="sm" onClick={addMetadataRequirement}>
            Add Field
          </Button>
        }
      >
        <div className="space-y-3">
          {requirements.version_metadata_requirements && requirements.version_metadata_requirements.length > 0 ? (
            requirements.version_metadata_requirements.map((req, index) => (
              <ItemCard key={index}>
                <div className="flex items-center gap-3">
                  <FormField label="Key" className="flex-1">
                    <input
                      type="text"
                      value={req.key}
                      onChange={(e) => updateMetadataRequirement(index, 'key', e.target.value)}
                      placeholder="e.g., buildNumber"
                      className="w-full rounded-lg border-line px-3 py-2 text-ui focus:border-accent focus:ring-accent"
                    />
                  </FormField>
                  <FormField label="Type" className="w-32">
                    <select
                      value={req.type || 'string'}
                      onChange={(e) => updateMetadataRequirement(index, 'type', e.target.value)}
                      className="w-full rounded-lg border-line px-3 py-2 text-ui focus:border-accent focus:ring-accent"
                    >
                      <option value="string">String</option>
                    </select>
                  </FormField>
                  <div className="pt-5">
                    <label className="flex items-center gap-2 text-ui text-dim cursor-pointer whitespace-nowrap">
                      <input
                        type="checkbox"
                        checked={req.optional || false}
                        onChange={(e) => updateMetadataRequirement(index, 'optional', e.target.checked)}
                        className="rounded border-line text-accent-text focus:ring-accent"
                      />
                      Optional
                    </label>
                  </div>
                  <div className="pt-5">
                    <Button
                      variant="ghost"
                      size="sm"
                      className="text-err-text hover:bg-err-bg"
                      onClick={() => removeMetadataRequirement(index)}
                    >
                      Remove
                    </Button>
                  </div>
                </div>
              </ItemCard>
            ))
          ) : (
            <p className="text-ui text-muted italic">No metadata requirements defined. Click "Add Field" to create one.</p>
          )}
        </div>
      </FormSection>

      {/* Artifact Requirements Section */}
      <FormSection
        label="Artifact Requirements"
        description="Define required or optional artifacts that must be attached to versions."
        action={
          <Button variant="secondary" size="sm" onClick={addArtifactRequirement}>
            Add Artifact
          </Button>
        }
      >
        <div className="space-y-3">
          {requirements.artifact_requirements && requirements.artifact_requirements.length > 0 ? (
            requirements.artifact_requirements.map((req, index) => (
              <ItemCard key={index}>
                <div className="flex items-center gap-3">
                  <FormField label="Name" className="flex-1">
                    <input
                      type="text"
                      value={req.name}
                      onChange={(e) => updateArtifactRequirement(index, 'name', e.target.value)}
                      placeholder="e.g., docker-image"
                      className="w-full rounded-lg border-line px-3 py-2 text-ui focus:border-accent focus:ring-accent"
                    />
                  </FormField>
                  <div className="pt-5">
                    <label className="flex items-center gap-2 text-ui text-dim cursor-pointer whitespace-nowrap">
                      <input
                        type="checkbox"
                        checked={req.optional || false}
                        onChange={(e) => updateArtifactRequirement(index, 'optional', e.target.checked)}
                        className="rounded border-line text-accent-text focus:ring-accent"
                      />
                      Optional
                    </label>
                  </div>
                  <div className="pt-5">
                    <Button
                      variant="ghost"
                      size="sm"
                      className="text-err-text hover:bg-err-bg"
                      onClick={() => removeArtifactRequirement(index)}
                    >
                      Remove
                    </Button>
                  </div>
                </div>
              </ItemCard>
            ))
          ) : (
            <p className="text-ui text-muted italic">No artifact requirements defined. Click "Add Artifact" to create one.</p>
          )}
        </div>
      </FormSection>
    </div>
  );
}
