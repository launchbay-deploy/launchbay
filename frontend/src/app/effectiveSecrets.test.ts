import { describe, expect, it } from 'vitest';
import { effectiveSecrets, secretEntryLabel, whereUsed } from './effectiveSecrets';

/**
 * A secret is the same on every deploy target, so what `secrets.X` means for
 * an application is one list: each name, the scope that wins, the wider scopes
 * it shadows, and where the application uses it. A secret's "where used" says
 * the same from the other side, per application.
 */

const DIRECT = 'spec.deploy.hooks.execute.steps[0].spec.message';

describe('secretEntryLabel', () => {
  it('names the target variable and the dimension values its entry applies to', () => {
    expect(
      secretEntryLabel({
        target_variable: 'db_creds',
        entry: 1,
        dimensions: { region: ['eu', 'us'], environment: ['prod'] },
      }),
    ).toBe('db_creds (environment: prod; region: eu, us)');
  });

  it('calls an entry naming no dimensions the default', () => {
    expect(secretEntryLabel({ target_variable: 'db_creds', entry: 0, dimensions: {} })).toBe('db_creds (default)');
  });
});

describe('effectiveSecrets', () => {
  it('gives each name its winning scope, the scopes it shadows and how the application uses it', () => {
    expect(
      effectiveSecrets([
        {
          name: 'DB_PASSWORD',
          id: 'group-secret',
          scope: 'application_group',
          backend: 'vault',
          shadows: [{ id: 'org-secret', scope: 'organization', backend: 'database' }],
          paths: [DIRECT],
          target_variable_entries: [{ target_variable: 'db_creds', entry: 1, dimensions: { environment: ['prod'] } }],
        },
      ]),
    ).toEqual([
      {
        name: 'DB_PASSWORD',
        scope: 'application group',
        backend: 'vault',
        shadows: ['organization (database)'],
        targetVariableEntries: ['db_creds (environment: prod)'],
        references: [DIRECT],
        used: true,
      },
    ]);
  });

  it('marks a visible name nothing in the application uses, and one that shadows nothing', () => {
    expect(
      effectiveSecrets([
        {
          name: 'API_TOKEN',
          id: 'org-secret',
          scope: 'organization',
          backend: 'database',
          shadows: [],
          paths: [],
          target_variable_entries: [],
        },
      ]),
    ).toEqual([
      {
        name: 'API_TOKEN',
        scope: 'organization',
        backend: 'database',
        shadows: [],
        targetVariableEntries: [],
        references: [],
        used: false,
      },
    ]);
  });

  it('keeps the order the API gives, which is by name', () => {
    const row = { id: 'x', scope: 'organization', backend: 'database', shadows: [], paths: [], target_variable_entries: [] };
    expect(effectiveSecrets([{ ...row, name: 'A' }, { ...row, name: 'B' }]).map((secret) => secret.name)).toEqual([
      'A',
      'B',
    ]);
  });
});

describe('whereUsed', () => {
  const app = {
    application_id: 'a1',
    application_name: 'Checkout',
    application_group_id: 'g1',
    application_group_name: 'Shop',
  };

  it('splits each application into target variable entries and direct references, sorted by application', () => {
    expect(
      whereUsed([
        {
          ...app,
          application_id: 'a2',
          application_name: 'Worker',
          paths: [DIRECT],
          target_variable_entries: [],
        },
        {
          ...app,
          paths: [],
          target_variable_entries: [
            { target_variable: 'db_creds', entry: 0, dimensions: {} },
            { target_variable: 'db_creds', entry: 1, dimensions: { environment: ['prod'] } },
          ],
        },
      ]),
    ).toEqual({
      summary: '2 applications use this secret',
      applications: [
        {
          id: 'a1',
          application: 'Checkout',
          group: 'Shop',
          targetVariableEntries: ['db_creds (default)', 'db_creds (environment: prod)'],
          references: [],
        },
        {
          id: 'a2',
          application: 'Worker',
          group: 'Shop',
          targetVariableEntries: [],
          references: [DIRECT],
        },
      ],
    });
  });

  it('says one application in the singular', () => {
    expect(whereUsed([{ ...app, paths: [DIRECT], target_variable_entries: [] }]).summary).toBe(
      'One application uses this secret',
    );
  });

  it('says nothing uses it when no application does', () => {
    expect(whereUsed([])).toEqual({ summary: 'No application uses this secret', applications: [] });
  });
});
