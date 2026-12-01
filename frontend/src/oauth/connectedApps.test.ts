import { describe, expect, it } from 'vitest';
import {
  connectedAppsLoadFailure,
  connectedAppsShown,
  describeAccess,
  describeRevokeFailure,
  installationLoadFailure,
  scopeTags,
} from './connectedApps';

describe('scopeTags', () => {
  const labels = (scopes: string[] | null | undefined) => scopeTags(scopes).map((tag) => tag.label);

  it('labels scopes with read first', () => {
    expect(labels(['deploy', 'read'])).toEqual(['Read', 'Deploy']);
    expect(labels(['configure', 'deploy', 'read'])).toEqual(['Read', 'Deploy', 'Configure']);
    expect(labels(['read'])).toEqual(['Read']);
  });

  it('keeps unknown scopes, after the known ones', () => {
    expect(labels(['admin', 'read'])).toEqual(['Read', 'admin']);
  });

  it('drops duplicates and copes with no scopes', () => {
    expect(labels(['read', 'read'])).toEqual(['Read']);
    expect(labels(null)).toEqual([]);
    expect(labels(undefined)).toEqual([]);
  });

  it('marks every scope but read as allowing more', () => {
    expect(scopeTags(['read', 'deploy', 'configure', 'admin']).map((tag) => tag.widensRead)).toEqual([
      false,
      true,
      true,
      true,
    ]);
  });
});

describe('describeAccess', () => {
  it('says whether the app can deploy', () => {
    expect(describeAccess(['read'])).toBe('Can look at applications and deploys');
    expect(describeAccess(['read', 'deploy'])).toContain('start or cancel deploys');
    expect(describeAccess(null)).toBe('Can look at applications and deploys');
  });

  it('says whether the app can change configuration', () => {
    expect(describeAccess(['read', 'configure'])).toBe(
      'Can look at applications and deploys, and change applications, their deployment rules and target variables, dimension groups, step sequences and step types',
    );
    expect(describeAccess(['read', 'deploy', 'configure'])).toBe(
      'Can look at applications and deploys, start or cancel deploys, and change applications, their deployment rules and target variables, dimension groups, step sequences and step types',
    );
  });
});

describe('connectedAppsShown', () => {
  it('hides the section when the installation has no MCP server', () => {
    expect(connectedAppsShown({ version: '1.0.0', mcp_url: null })).toBe(false);
  });

  it('shows it when there is one', () => {
    expect(connectedAppsShown({ version: '1.0.0', mcp_url: 'https://launchbay.example.com/mcp' })).toBe(true);
  });
});

describe('connectedAppsLoadFailure', () => {
  it('treats a 404 as a failure, not as MCP being off', () => {
    // Whether MCP is on comes from the installation. A 404 listing grants on
    // an installation that has MCP is a fault, and hiding the section would
    // take away the way to revoke an app.
    expect(connectedAppsLoadFailure(404)).toMatchObject({ kind: 'error', message: expect.stringContaining('HTTP 404') });
  });

  it('explains other failures', () => {
    expect(connectedAppsLoadFailure(401)).toMatchObject({ kind: 'error', message: expect.stringContaining('session') });
    expect(connectedAppsLoadFailure(500)).toMatchObject({ kind: 'error', message: expect.stringContaining('HTTP 500') });
    expect(connectedAppsLoadFailure(undefined)).toMatchObject({ kind: 'error', message: expect.stringContaining('reach') });
  });
});

describe('installationLoadFailure', () => {
  it('says what could not be checked, rather than blaming the connected apps', () => {
    const failure = installationLoadFailure(500);
    expect(failure).toMatchObject({ kind: 'error', message: expect.stringContaining('MCP server (HTTP 500)') });
    expect(failure.message).not.toContain('connected apps');
  });

  it('words an ended session and an unreachable API like the other failures', () => {
    expect(installationLoadFailure(401)).toEqual(connectedAppsLoadFailure(401));
    expect(installationLoadFailure(undefined)).toEqual(connectedAppsLoadFailure(undefined));
  });
});

describe('describeRevokeFailure', () => {
  it('names the app', () => {
    expect(describeRevokeFailure(404, 'Claude')).toContain('Claude was already disconnected');
    expect(describeRevokeFailure(500, 'Claude')).toContain('Could not revoke Claude');
  });

  it('explains an ended session and an unreachable API', () => {
    expect(describeRevokeFailure(401, 'Claude')).toContain('session');
    expect(describeRevokeFailure(undefined, 'Claude')).toContain('reach');
  });
});
