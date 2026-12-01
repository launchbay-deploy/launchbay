/**
 * The step sequence a new application is created with: one step that waits a
 * second. The API saves it when the application is created; the editor offers
 * it, unsaved, to an application from before that, which has none.
 */
export const EXAMPLE_STEP_SEQUENCE = {
  name: 'deploy',
  type: 'StepSequence/v1',
  spec: {
    deploy: {
      hooks: {
        execute: {
          steps: [{ name: 'wait', type: 'stdlib.wait', spec: { waitTimeSecs: 1 } }],
        },
      },
    },
  },
};

/**
 * What the step sequence editor starts with: the application's saved step
 * sequence, or, when it has none, the example as an unsaved change. Never a
 * sequence that looks saved but is not.
 */
export function initialStepSequence(stored: object | null | undefined): { text: string; saved: boolean } {
  if (stored && Object.keys(stored).length > 0) {
    return { text: JSON.stringify(stored, null, 2), saved: true };
  }
  return { text: JSON.stringify(EXAMPLE_STEP_SEQUENCE, null, 2), saved: false };
}
