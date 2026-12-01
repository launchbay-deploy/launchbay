import { describe, expect, it } from 'vitest';
import { EXAMPLE_STEP_SEQUENCE, initialStepSequence } from './stepSequenceDraft';

describe('initialStepSequence', () => {
  it('shows a saved step sequence as saved', () => {
    const stored = { type: 'StepSequence/v1', name: 'mine', spec: {} };
    expect(initialStepSequence(stored)).toEqual({ text: JSON.stringify(stored, null, 2), saved: true });
  });

  it('offers the example, unsaved, to an application without a step sequence', () => {
    for (const stored of [undefined, null, {}]) {
      expect(initialStepSequence(stored)).toEqual({ text: JSON.stringify(EXAMPLE_STEP_SEQUENCE, null, 2), saved: false });
    }
  });

  it('is the example a new application is created with', () => {
    expect(EXAMPLE_STEP_SEQUENCE).toEqual({
      name: 'deploy',
      type: 'StepSequence/v1',
      spec: { deploy: { hooks: { execute: { steps: [{ name: 'wait', type: 'stdlib.wait', spec: { waitTimeSecs: 1 } }] } } } },
    });
  });
});
