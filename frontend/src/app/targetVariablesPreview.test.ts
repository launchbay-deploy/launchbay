import { describe, expect, it } from 'vitest';
import { previewTable } from './targetVariablesPreview';

describe('previewTable', () => {
  const response = {
    problems: [],
    dimensions: ['env', 'provider'],
    variables: ['target_server', 'region'],
    read_by_steps: [true, false],
    undeclared_reads: [],
    rows: [
      { dimensions: ['dev', 'aws'], cells: [{ value: 'non-prod', entry: 1 }, {}] },
      { dimensions: ['prod', 'azure'], cells: [{ value: '', entry: 2 }, { tied_entries: [1, 2, 4] }] },
    ],
  };

  it('is a row per valid combination, dimension values first, a cell per variable', () => {
    const table = previewTable(response);
    expect(table.problems).toEqual([]);
    expect(table.dimensions).toEqual(['env', 'provider']);
    expect(table.variables).toEqual(['target_server', 'region']);
    expect(table.rows.map((row) => row.dimensions)).toEqual([
      ['dev', 'aws'],
      ['prod', 'azure'],
    ]);
  });

  it('shows a secret-valued cell as the secret and the scope it is found at, apart from literal values', () => {
    const table = previewTable({
      ...response,
      variables: ['db_creds'],
      rows: [
        {
          dimensions: ['dev', 'aws'],
          cells: [{ secret: { name: 'DB_CREDS_2', scope: 'application_group', backend: 'vault' }, entry: 2 }],
        },
      ],
    });
    expect(table.rows[0].cells[0]).toEqual({
      kind: 'secret',
      text: 'DB_CREDS_2 (application group)',
      title: 'db_creds: secret DB_CREDS_2 from the application group scope, backend vault, by entry 2',
    });
  });

  it('marks a secret entry whose secret cannot be pinned here', () => {
    const table = previewTable({
      ...response,
      variables: ['db_creds'],
      rows: [{ dimensions: ['dev', 'aws'], cells: [{ unpinnable_secret: 'DB_CERDS_2', entry: 2 }] }],
    });
    expect(table.rows[0].cells[0]).toEqual({
      kind: 'unpinnable',
      text: 'DB_CERDS_2 (cannot be pinned)',
      title:
        'db_creds: entry 2 names secret DB_CERDS_2, but no scope this application sees holds one that applies here; a deploy here is refused',
    });
  });

  it('says which entry supplied a value, and keeps an empty string as a value', () => {
    const [first, second] = previewTable(response).rows;
    expect(first.cells[0]).toEqual({ kind: 'value', text: 'non-prod', title: 'target_server: from entry 1' });
    expect(second.cells[0]).toEqual({ kind: 'value', text: '', title: 'target_server: from entry 2' });
  });

  it('marks a variable with no value here', () => {
    expect(previewTable(response).rows[0].cells[1]).toEqual({
      kind: 'none',
      text: 'no value',
      title: 'region: no entry applies here, so a deploy whose steps read it is refused',
    });
  });

  it('marks a conflicting tie with the entries that tie', () => {
    expect(previewTable(response).rows[1].cells[1]).toEqual({
      kind: 'tie',
      text: 'entries 1, 2 and 4 tie',
      title: 'region: entries 1, 2 and 4 tie here with different values; saving is refused',
    });
  });

  it('keeps the problems, and has no rows when the API gives none', () => {
    const table = previewTable({
      problems: ['target variable "x": bad'],
      dimensions: ['env'],
      variables: ['x'],
      rows: [],
      read_by_steps: [false],
      undeclared_reads: [],
    });
    expect(table.problems).toEqual(['target variable "x": bad']);
    expect(table.rows).toEqual([]);
  });

  it('reads missing lists as empty', () => {
    expect(previewTable({
        problems: null,
        dimensions: null,
        variables: null,
        rows: null,
        read_by_steps: null,
        undeclared_reads: null,
      })).toEqual({
      problems: [],
      dimensions: [],
      variables: [],
      rows: [],
    });
  });
});
