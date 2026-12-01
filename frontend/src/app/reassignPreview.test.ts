import { describe, expect, it } from 'vitest';
import type { ReassignDimensionGroupPreviewResponseModel } from '../generated/src/models';
import { canReassign, formatTarget, plural, strandedTargetVariableEntry, strandsNothing } from './reassignPreview';

const preview = (
  overrides: Partial<ReassignDimensionGroupPreviewResponseModel> = {},
): ReassignDimensionGroupPreviewResponseModel =>
  ({
    dimension_group_id: 'g',
    unchanged: false,
    invalid_deploy_count: 0,
    invalid_combinations: [],
    invalid_live_versions: [],
    deployment_rules: [],
    target_variables: [],
    step_sequence_references: [],
    blocking_deploys: [],
    ...overrides,
  }) as ReassignDimensionGroupPreviewResponseModel;

describe('formatTarget', () => {
  it('orders dimensions by name', () => {
    expect(formatTarget({ provider: 'azure', env: 'prod' })).toBe('env=prod · provider=azure');
  });
});

describe('strandsNothing', () => {
  it('is true for an empty preview', () => {
    expect(strandsNothing(preview())).toBe(true);
  });

  it('is false when a deploy, live version, rule, target variable entry or step sequence read would be stranded', () => {
    expect(strandsNothing(preview({ invalid_deploy_count: 2 }))).toBe(false);
    expect(strandsNothing(preview({ invalid_live_versions: [{ dimensions: {}, version: '1' }] }))).toBe(false);
    expect(strandsNothing(preview({ deployment_rules: [{ index: 0, reason: 'x' }] }))).toBe(false);
    expect(strandsNothing(preview({ target_variables: [{ name: 'target_server', entry: 2, reason: 'x' }] }))).toBe(false);
    expect(
      strandsNothing(
        preview({ step_sequence_references: [{ reference: 'target.provider', location: 'step "log"', reason: 'x' }] }),
      ),
    ).toBe(false);
  });
});

describe('canReassign', () => {
  it('allows a different group with nothing live, even when things would be stranded', () => {
    expect(canReassign(preview({ invalid_deploy_count: 3 }))).toBe(true);
  });

  it('refuses while a deploy has not finished', () => {
    expect(
      canReassign(
        preview({
          blocking_deploys: [{ deploy_id: 'd', version: '1', status: 'running', dimensions: {}, started_at: new Date() }],
        }),
      ),
    ).toBe(false);
  });

  it('refuses the group the application already uses', () => {
    expect(canReassign(preview({ unchanged: true }))).toBe(false);
  });
});

describe('plural', () => {
  it('pluralises by count', () => {
    expect(plural(1, 'deploy')).toBe('1 deploy');
    expect(plural(3, 'deploy')).toBe('3 deploys');
  });
});

describe('strandedTargetVariableEntry', () => {
  it('names a literal entry by its variable and position', () => {
    expect(strandedTargetVariableEntry({ name: 'target_server', entry: 3, reason: 'x' })).toBe('target_server, entry 3');
  });

  it('names a secret entry by the secret it names too', () => {
    expect(strandedTargetVariableEntry({ name: 'db_creds', entry: 2, secret: 'DB_CREDS_2', reason: 'x' })).toBe(
      'db_creds, entry 2 (secret DB_CREDS_2)',
    );
  });
});
