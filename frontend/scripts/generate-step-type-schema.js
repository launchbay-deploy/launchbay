// Extracts the step type entry spec schemas from the OpenAPI document so the
// step type editor validates against the backend's own model.
//
// Before this existed the editor carried a hand-written copy, which drifted
// every time the Go model gained a field: `kind` was missing for a while and
// the editor underlined a valid property as one that is not allowed, and
// `skipPodDeletion` was missing too. See TRO-33.
//
// Run as part of `npm run generate-client`, after the spec is regenerated.

import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const specPath = resolve(here, '..', 'openapi.json');
const outPath = resolve(here, '..', 'src', 'generated', 'stepTypeSchemas.ts');

// The editor validates one entry spec. Everything else it needs hangs off this
// by $ref, so nothing has to be listed here by hand.
const ROOT = 'StepTypeEntrySpec';

// `discriminator` is an OpenAPI keyword that JSON Schema has no notion of, and
// it is redundant here: each oneOf branch pins `type` to a single value, which
// is what actually selects the branch. Nothing else is stripped. A keyword like
// `nullable` carries meaning, so dropping it would tighten validation rather
// than tidy it, and monaco ignores what it does not recognise anyway.

const spec = JSON.parse(readFileSync(specPath, 'utf8'));
const schemas = spec.components?.schemas ?? {};

// inline replaces every $ref with the schema it points at. The editor hands
// monaco a plain object with no way to resolve a reference, and these schemas
// are small and acyclic, so inlining is simpler than teaching it to.
function inline(node, seen = []) {
  if (Array.isArray(node)) return node.map((item) => inline(item, seen));
  if (node === null || typeof node !== 'object') return node;

  if (typeof node.$ref === 'string') {
    const name = node.$ref.replace('#/components/schemas/', '');
    if (!Object.hasOwn(schemas, name)) {
      throw new Error(`${specPath} refers to a schema it does not define: ${node.$ref}`);
    }
    if (seen.includes(name)) {
      throw new Error(
        `${name} refers to itself. Inlining cannot express that; the editor would need a $ref-aware schema.`
      );
    }
    const resolved = inline(schemas[name], [...seen, name]);

    // OpenAPI 3.1 allows a $ref to carry siblings, which override what it
    // points at. Returning the target alone would drop them silently.
    const siblings = inline({ ...node, $ref: undefined }, seen);
    delete siblings.$ref;
    return Object.keys(siblings).length > 0 ? { ...resolved, ...siblings } : resolved;
  }

  const out = {};
  for (const [key, value] of Object.entries(node)) {
    if (key === 'discriminator') continue;
    out[key] = inline(value, seen);
  }
  return out;
}

const entrySpec = inline({ $ref: `#/components/schemas/${ROOT}` });

// The editor narrows to one implementation once the step type is known, so the
// branches are exported individually as well as inside the oneOf.
const branches = entrySpec.properties?.spec?.oneOf ?? [];
const specsByType = {};
for (const branch of branches) {
  const values = branch.properties?.type?.enum ?? [];
  if (values.length !== 1) {
    throw new Error(
      `A spec branch does not pin its "type" to one value, so the editor cannot tell which implementation it is: ${JSON.stringify(values)}`
    );
  }
  specsByType[values[0]] = branch;
}

// What the editor depends on, asserted here so a broken extraction fails the
// generation rather than quietly producing a schema that accepts anything.
function check(condition, message) {
  if (!condition) throw new Error(`Extracted schema is not usable: ${message}`);
}

// These are deliberately about shape and never about a particular field. An
// assertion naming, say, "skipPodDeletion" would put a backend field name back
// in the frontend, which is the coupling this script exists to remove: renaming
// it in Go would then break generation until someone edited this file.
const input = entrySpec.properties?.inputDefinition?.items;
check(entrySpec.additionalProperties === false, 'the entry spec would accept unknown properties');
check(input?.additionalProperties === false, 'an input definition would accept unknown properties');
check(Object.keys(input?.properties ?? {}).length > 0, 'an input definition has no properties at all');
check(Object.keys(specsByType).length > 0, 'no spec implementations; has the oneOf moved or been renamed?');
for (const [name, branch] of Object.entries(specsByType)) {
  check(branch.additionalProperties === false, `the ${name} spec would accept unknown properties`);
}

const file = `// Generated from openapi.json by scripts/generate-step-type-schema.js.
// Do not edit: run \`npm run generate-client\`.
//
// The step type editor validates against these. They come from the backend's
// own model so that a field added there reaches the editor without anyone
// editing a second copy. See TRO-33.

/** The whole entry spec, with every implementation's spec allowed. */
export const stepTypeEntrySpecSchema = ${JSON.stringify(entrySpec, null, 2)} as const;

/** The step type implementations the backend publishes. */
export type StepTypeImplementation = ${Object.keys(specsByType).map((n) => `'${n}'`).join(' | ')};

/** One spec schema per implementation, for narrowing the editor. */
export const stepTypeSpecSchemas: Record<StepTypeImplementation, unknown> = ${JSON.stringify(specsByType, null, 2)};
`;

mkdirSync(dirname(outPath), { recursive: true });
writeFileSync(outPath, file);

console.log(
  `Wrote ${outPath.replace(resolve(here, '..'), 'frontend')} ` +
    `(${Object.keys(specsByType).length} step type implementations)`
);
