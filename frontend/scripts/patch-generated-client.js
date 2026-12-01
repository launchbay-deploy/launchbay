#!/usr/bin/env node

/**
 * Post-generation patch for OpenAPI generated client.
 *
 * Fixes known OpenAPI Generator bugs:
 * - Missing imports for discriminated union types in StepTypeEntrySpecSpec.ts
 * - Wrong variable name in ToJSONTyped default case (json vs value)
 */

import fs from 'fs';
import path from 'path';
import { fileURLToPath } from 'url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const generatedDir = path.join(__dirname, '..', 'src', 'generated', 'src', 'models');

const patches = [
  {
    file: 'StepTypeEntrySpecSpec.ts',
    description: 'Add missing imports for discriminated union types',
    patch: (content) => {
      // Check if imports already exist
      if (content.includes("import { RunKubernetesPodV1SpecFromJSONTyped")) {
        console.log('  - Imports already present, skipping');
        return content;
      }

      // Find the position after the full license header comment block
      // Look for "Do not edit the class manually." which ends the header
      const headerEndMarker = 'Do not edit the class manually.\n */';
      let insertPoint = content.indexOf(headerEndMarker);

      if (insertPoint === -1) {
        // Fallback: find after eslint-disable comment
        const fallbackMarker = '/* eslint-disable */\n';
        insertPoint = content.indexOf(fallbackMarker);
        if (insertPoint !== -1) {
          insertPoint += fallbackMarker.length;
        }
      } else {
        insertPoint += headerEndMarker.length + 1; // +1 for newline
      }

      if (insertPoint === -1) {
        console.error('  - Could not find insertion point');
        return content;
      }

      const imports = `
// WORKAROUND: OpenAPI generator bug - missing imports for discriminated union types
// This import block is auto-added by scripts/patch-generated-client.js
import type { RunArgoWorkflowV1Spec } from './RunArgoWorkflowV1Spec';
import { RunArgoWorkflowV1SpecFromJSONTyped, RunArgoWorkflowV1SpecToJSON } from './RunArgoWorkflowV1Spec';
import type { RunDockerContainerV1Spec } from './RunDockerContainerV1Spec';
import { RunDockerContainerV1SpecFromJSONTyped, RunDockerContainerV1SpecToJSON } from './RunDockerContainerV1Spec';
import type { RunKubernetesPodV1Spec } from './RunKubernetesPodV1Spec';
import { RunKubernetesPodV1SpecFromJSONTyped, RunKubernetesPodV1SpecToJSON } from './RunKubernetesPodV1Spec';
`;

      return content.slice(0, insertPoint) + imports + content.slice(insertPoint);
    }
  },
  {
    file: 'StepTypeEntrySpecSpec.ts',
    description: 'Fix wrong variable name in ToJSONTyped default case',
    patch: (content) => {
      // The generator incorrectly uses 'json' instead of 'value' in the default case
      // of StepTypeEntrySpecSpecToJSONTyped. We need to be specific to only fix
      // the ToJSONTyped function, not FromJSONTyped (which correctly uses 'json')
      const buggyPattern = /(export function StepTypeEntrySpecSpecToJSONTyped[\s\S]*?default:\s*\n\s*)return json;/;
      if (!buggyPattern.test(content)) {
        console.log('  - Pattern not found or already fixed, skipping');
        return content;
      }
      return content.replace(buggyPattern, '$1return value;');
    }
  }
];

console.log('Patching generated OpenAPI client...');

for (const { file, description, patch } of patches) {
  const filePath = path.join(generatedDir, file);

  console.log(`\nPatching ${file}: ${description}`);

  if (!fs.existsSync(filePath)) {
    console.log(`  - File not found, skipping`);
    continue;
  }

  const content = fs.readFileSync(filePath, 'utf-8');
  const patched = patch(content);

  if (patched !== content) {
    fs.writeFileSync(filePath, patched);
    console.log('  - Patched successfully');
  }
}

console.log('\nDone!');
