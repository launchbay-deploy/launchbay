import { describe, expect, it } from 'vitest';
import { deployTargetVariables } from './deployTargetVariables';

/**
 * A deploy records the target variable values it was created with, so its
 * detail page can answer "what server did that prod deploy use?", and for a
 * secret-valued target variable "which credentials did it use?".
 */

describe('deployTargetVariables', () => {
  it('lists each target variable with its value, sorted by name', () => {
    expect(
      deployTargetVariables({ DB_HOST: { value: 'db.prod-us' }, API_URL: { value: 'https://api.prod' } }),
    ).toEqual([
      { name: 'API_URL', kind: 'value', value: 'https://api.prod', empty: false },
      { name: 'DB_HOST', kind: 'value', value: 'db.prod-us', empty: false },
    ]);
  });

  it('keeps an empty string as a value, marked empty', () => {
    expect(deployTargetVariables({ BANNER: { value: '' } })).toEqual([
      { name: 'BANNER', kind: 'value', value: '', empty: true },
    ]);
  });

  it('shows a secret-valued target variable as the secret it was pinned to, with its scope and backend', () => {
    expect(
      deployTargetVariables({
        db_creds: { secret: { name: 'DB_CREDS_2', scope: 'application_group', backend: 'vault' } },
        target_server: { value: 'prod-server' },
      }),
    ).toEqual([
      {
        name: 'db_creds',
        kind: 'secret',
        secret: 'DB_CREDS_2',
        scope: 'application group',
        backend: 'vault',
        shown: 'DB_CREDS_2 (application group, vault)',
      },
      { name: 'target_server', kind: 'value', value: 'prod-server', empty: false },
    ]);
  });

  it('is empty for a deploy without target variables', () => {
    expect(deployTargetVariables({})).toEqual([]);
  });

  it('is empty when the deploy carries no target variables at all', () => {
    expect(deployTargetVariables(undefined)).toEqual([]);
  });
});
