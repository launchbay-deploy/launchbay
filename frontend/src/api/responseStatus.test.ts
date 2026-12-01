import { describe, expect, it } from 'vitest';
import { ResponseError } from '../generated/src/runtime';
import { responseLocatedProblems, responseProblems } from './responseStatus';

function refused(body: unknown): ResponseError {
  return new ResponseError(new Response(JSON.stringify(body), { status: 409 }), 'Response returned an error code');
}

describe('responseProblems', () => {
  it("gives each problem the API listed, by its message", async () => {
    const err = refused({
      detail: '"branch" cannot be made open while something names one of its values',
      errors: [
        { message: 'rule 2 names values of "branch"', location: 'config.rules[1]' },
        { message: 'web: target variable "server" entry 1 names values of "branch"', location: 'applications.web' },
      ],
    });
    await expect(responseProblems(err)).resolves.toEqual([
      'rule 2 names values of "branch"',
      'web: target variable "server" entry 1 names values of "branch"',
    ]);
  });

  it('is empty when the API listed none, or there was no answer', async () => {
    await expect(responseProblems(refused({ detail: 'no' }))).resolves.toEqual([]);
    await expect(responseProblems(new Error('offline'))).resolves.toEqual([]);
  });
});

describe('responseLocatedProblems', () => {
  it('gives each problem with where it is', async () => {
    const err = refused({
      detail: 'the requirements cannot be saved',
      errors: [{ message: 'Deployment rule 1: a name is required', location: 'body.deployment_requirements.rules[0].name' }],
    });
    await expect(responseLocatedProblems(err)).resolves.toEqual([
      { message: 'Deployment rule 1: a name is required', location: 'body.deployment_requirements.rules[0].name' },
    ]);
  });
});
