import JsonYamlEditor from './JsonYamlEditor';
import {
  stepTypeEntrySpecSchema,
  stepTypeSpecSchemas,
  type StepTypeImplementation
} from '../generated/stepTypeSchemas';

interface StepTypeRegistryEditorProps {
  value: string;
  onChange: (value: string) => void;
  // Named by the generator, so adding an implementation in Go offers it here
  // and a typo is a type error rather than a silent fall back to the oneOf.
  stepType?: StepTypeImplementation;
}

// The schema comes from the backend's own model, by way of the OpenAPI
// document, so a field added there reaches the editor without anyone editing a
// second copy. It used to be written by hand here and drifted: `kind` and
// `skipPodDeletion` were both missing, and because an input definition is
// declared additionalProperties: false, the editor underlined a valid property
// as one that is not allowed. See scripts/generate-step-type-schema.js.
//
// Once the step type is known the editor validates against that one
// implementation rather than the oneOf of all three, so a mistake is reported
// against the spec the user is actually writing rather than as "matches none
// of the three".
const buildSchema = (stepType?: StepTypeImplementation) => {
  const schema: Record<string, unknown> = {
    $schema: 'http://json-schema.org/draft-07/schema#',
    title: 'Step Type Entry Spec',
    description: 'Configuration for a step type registry entry',
    ...stepTypeEntrySpecSchema
  };

  const narrowed = stepType ? stepTypeSpecSchemas[stepType] : undefined;
  if (!narrowed) return schema;

  const properties = schema.properties as Record<string, unknown>;
  return { ...schema, properties: { ...properties, spec: narrowed } };
};

export default function StepTypeRegistryEditor({ value, onChange, stepType }: StepTypeRegistryEditorProps) {
  const schema = buildSchema(stepType);
  return <JsonYamlEditor value={value} onChange={onChange} schema={schema} />;
}
