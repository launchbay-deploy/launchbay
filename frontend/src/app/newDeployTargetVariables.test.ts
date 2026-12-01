import { describe, expect, it } from 'vitest';
import { newDeployTargetVariables } from './newDeployTargetVariables';

describe('newDeployTargetVariables', () => {
  const preview = {
    problems: [],
    dimensions: ['env', 'provider'],
    variables: ['target_server', 'region', 'unread_gap', 'tied'],
    read_by_steps: [true, true, false, false],
    undeclared_reads: [],
    rows: [
      {
        dimensions: ['dev', 'aws'],
        cells: [{ value: 'non-prod', entry: 1 }, {}, {}, { value: 'x', entry: 1 }],
      },
      {
        dimensions: ['prod', 'aws'],
        cells: [{ value: 'prod-server', entry: 2 }, { value: '', entry: 1 }, {}, { tied_entries: [1, 3] }],
      },
    ],
  };
  const devAws = { env: 'dev', provider: 'aws' };
  const prodAws = { provider: 'aws', env: 'prod' };

  it('gives every target variable its value for the chosen deploy target, from the row for it', () => {
    const result = newDeployTargetVariables(preview, devAws);
    expect(result.kind).toBe('resolved');
    if (result.kind !== 'resolved') return;
    expect(result.cells.map((cell) => cell.name)).toEqual(['target_server', 'region', 'unread_gap', 'tied']);
    expect(result.cells[0]).toEqual({
      name: 'target_server',
      text: 'non-prod',
      severity: 'value',
      title: 'target_server: from entry 1',
    });
    expect(result.cells[3]).toMatchObject({ text: 'x', severity: 'value' });
  });

  it('shows a secret-valued target variable as the secret it would get and where it is found', () => {
    const result = newDeployTargetVariables(
      {
        ...preview,
        variables: ['db_creds'],
        read_by_steps: [true],
        rows: [
          {
            dimensions: ['dev', 'aws'],
            cells: [{ secret: { name: 'DB_CREDS_2', scope: 'organization', backend: 'database' }, entry: 2 }],
          },
        ],
      },
      devAws,
    );
    expect(result).toEqual({
      kind: 'resolved',
      cells: [
        {
          name: 'db_creds',
          text: '→ DB_CREDS_2 (organization)',
          severity: 'secret',
          title: 'db_creds: secret DB_CREDS_2 from the organization scope, backend database, by entry 2',
        },
      ],
      refusals: [],
    });
  });

  it('flags a secret that cannot be pinned for the target, whether or not a step reads it', () => {
    const result = newDeployTargetVariables(
      {
        ...preview,
        variables: ['db_creds'],
        read_by_steps: [false],
        rows: [{ dimensions: ['dev', 'aws'], cells: [{ unpinnable_secret: 'DB_CERDS_2', entry: 2 }] }],
      },
      devAws,
    );
    expect(result).toEqual({
      kind: 'resolved',
      cells: [
        {
          name: 'db_creds',
          text: '→ DB_CERDS_2 (cannot be pinned)',
          severity: 'refused',
          title:
            'db_creds: entry 2 names secret DB_CERDS_2, but no scope this application sees holds one that applies to this deploy target; the deploy will be refused',
        },
      ],
      refusals: ['db_creds: secret DB_CERDS_2 cannot be pinned for this deploy target'],
    });
  });

  it('matches the row by dimension name, whatever order the target lists them in', () => {
    const result = newDeployTargetVariables(preview, prodAws);
    if (result.kind !== 'resolved') throw new Error(result.kind);
    expect(result.cells[0].text).toBe('prod-server');
  });

  it('keeps an empty string as a value, told apart from no value', () => {
    const result = newDeployTargetVariables(preview, prodAws);
    if (result.kind !== 'resolved') throw new Error(result.kind);
    expect(result.cells[1]).toEqual({
      name: 'region',
      text: '(empty string)',
      severity: 'empty',
      title: 'region: the empty string, from entry 1',
    });
  });

  it('refuses a variable a step reads that has no value for the target, naming it', () => {
    const result = newDeployTargetVariables(preview, devAws);
    if (result.kind !== 'resolved') throw new Error(result.kind);
    expect(result.cells[1]).toMatchObject({ name: 'region', text: 'no value', severity: 'refused' });
    expect(result.refusals).toEqual(['region has no value for this deploy target, and a step reads it']);
  });

  it('only mutes a variable with no value that no step reads', () => {
    const result = newDeployTargetVariables(preview, devAws);
    if (result.kind !== 'resolved') throw new Error(result.kind);
    expect(result.cells[2]).toEqual({
      name: 'unread_gap',
      text: 'no value for this target',
      severity: 'unread',
      title: 'unread_gap: no entry applies to this deploy target; no step reads it, so the deploy is not refused',
    });
  });

  it('refuses a conflicting tie whether or not a step reads it, naming the entries', () => {
    const result = newDeployTargetVariables(preview, prodAws);
    if (result.kind !== 'resolved') throw new Error(result.kind);
    expect(result.cells[3]).toMatchObject({ name: 'tied', text: 'entries 1 and 3 tie', severity: 'refused' });
    expect(result.refusals).toEqual(['tied: entries 1 and 3 tie with different values on this deploy target']);
  });

  it('refuses a name the steps read that is not declared, after the declared variables', () => {
    const result = newDeployTargetVariables({ ...preview, undeclared_reads: ['db_host'] }, devAws);
    if (result.kind !== 'resolved') throw new Error(result.kind);
    expect(result.cells[4]).toMatchObject({ name: 'db_host', text: 'not declared', severity: 'refused' });
    expect(result.refusals).toContain('a step reads db_host, which is not a target variable of this application');
  });

  it('is nothing for an application without target variables whose steps read none', () => {
    expect(
      newDeployTargetVariables(
        { problems: [], dimensions: ['env'], variables: [], read_by_steps: [], undeclared_reads: [], rows: [] },
        { env: 'dev' },
      ),
    ).toEqual({ kind: 'none' });
  });

  it('still refuses reads when the application declares no target variables at all', () => {
    const result = newDeployTargetVariables(
      {
        problems: [],
        dimensions: ['env'],
        variables: [],
        read_by_steps: [],
        undeclared_reads: ['db_host'],
        rows: [{ dimensions: ['dev'], cells: [] }],
      },
      { env: 'dev' },
    );
    if (result.kind !== 'resolved') throw new Error(result.kind);
    expect(result.cells.map((cell) => cell.name)).toEqual(['db_host']);
    expect(result.refusals).toHaveLength(1);
  });

  it('cannot say when the saved target variables have problems other than ties, so there are no rows', () => {
    expect(
      newDeployTargetVariables(
        { ...preview, problems: ['target variable "a": dimension "region" is not declared'], rows: [] },
        devAws,
      ),
    ).toEqual({
      kind: 'unavailable',
      reason: 'the saved target variables have problems: target variable "a": dimension "region" is not declared',
    });
  });

  it('cannot say for a target that is not a valid combination', () => {
    expect(newDeployTargetVariables(preview, { env: 'staging', provider: 'aws' })).toEqual({
      kind: 'unavailable',
      reason: 'this deploy target is not a valid combination',
    });
  });
});
