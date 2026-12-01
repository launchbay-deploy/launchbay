import { describe, expect, it } from 'vitest';
import {
  decideConsentRoute,
  describeConsentFailure,
  isConsentRoute,
  parseAuthorizationRequestId,
  scopesToApprove,
  signInReturnPath,
} from './consentRoute';

const ID = '3f2b8c1e-9d4a-4b7e-a1c2-5e6f7a8b9c0d';

describe('isConsentRoute', () => {
  it('recognises the consent route', () => {
    expect(isConsentRoute({ pathname: '/oauth/consent' })).toBe(true);
    expect(isConsentRoute({ pathname: '/oauth/consent/' })).toBe(true);
  });

  it('ignores other routes', () => {
    expect(isConsentRoute({ pathname: '/' })).toBe(false);
    expect(isConsentRoute({ pathname: '/oauth/consent/extra' })).toBe(false);
    expect(isConsentRoute({ pathname: '/orgs/acme/oauth/consent' })).toBe(false);
  });
});

describe('parseAuthorizationRequestId', () => {
  it('reads the request parameter', () => {
    expect(parseAuthorizationRequestId(`?request=${ID}`)).toBe(ID);
    expect(parseAuthorizationRequestId(`?foo=bar&request=${ID}`)).toBe(ID);
  });

  it('normalises case', () => {
    expect(parseAuthorizationRequestId(`?request=${ID.toUpperCase()}`)).toBe(ID);
  });

  it('refuses a missing, empty or malformed request', () => {
    expect(parseAuthorizationRequestId('')).toBeUndefined();
    expect(parseAuthorizationRequestId('?request=')).toBeUndefined();
    expect(parseAuthorizationRequestId('?request=not-a-uuid')).toBeUndefined();
    expect(parseAuthorizationRequestId(`?request=${ID}x`)).toBeUndefined();
  });
});

describe('decideConsentRoute', () => {
  const consent = { pathname: '/oauth/consent', search: `?request=${ID}` };

  it('leaves other routes alone', () => {
    expect(decideConsentRoute({ pathname: '/orgs/acme/deploys', search: '' }, true)).toBeUndefined();
    expect(decideConsentRoute({ pathname: '/', search: `?request=${ID}` }, false)).toBeUndefined();
  });

  it('asks a signed-out person to sign in first', () => {
    expect(decideConsentRoute(consent, false)).toEqual({ kind: 'sign-in' });
  });

  it('shows the consent screen to a signed-in person', () => {
    expect(decideConsentRoute(consent, true)).toEqual({ kind: 'consent', authorizationRequestId: ID });
  });

  it('shows an error for a link without a usable request, signed in or not', () => {
    for (const search of ['', '?request=', '?request=nope']) {
      expect(decideConsentRoute({ pathname: '/oauth/consent', search }, false)?.kind).toBe('error');
      expect(decideConsentRoute({ pathname: '/oauth/consent', search }, true)?.kind).toBe('error');
    }
  });
});

describe('signInReturnPath', () => {
  it('comes back to the consent route with its request', () => {
    expect(signInReturnPath({ pathname: '/oauth/consent', search: `?request=${ID}` })).toBe(
      `/oauth/consent?request=${ID}`,
    );
  });

  it('goes home from anywhere else', () => {
    expect(signInReturnPath({ pathname: '/orgs/acme/deploys', search: '?x=1' })).toBe('/');
    expect(signInReturnPath({ pathname: '/', search: '' })).toBe('/');
  });

  it('goes home from a consent link without a usable request', () => {
    expect(signInReturnPath({ pathname: '/oauth/consent', search: '?request=nope' })).toBe('/');
  });
});

describe('scopesToApprove', () => {
  it('always includes read', () => {
    expect(scopesToApprove({ deploy: false, configure: false })).toEqual(['read']);
  });

  it('adds each ticked scope, in the order the screen shows them', () => {
    expect(scopesToApprove({ deploy: true, configure: false })).toEqual(['read', 'deploy']);
    expect(scopesToApprove({ deploy: false, configure: true })).toEqual(['read', 'configure']);
    expect(scopesToApprove({ deploy: true, configure: true })).toEqual(['read', 'deploy', 'configure']);
  });
});

describe('describeConsentFailure', () => {
  it('explains an expired, decided or unknown request', () => {
    expect(
      describeConsentFailure(404, { detail: 'authorization request not found, expired or already decided' }),
    ).toMatch(/expired, has already been approved or denied, or does not exist/);
    expect(describeConsentFailure(404, undefined)).toMatch(/expired/);
  });

  it('says so when MCP is not enabled', () => {
    expect(describeConsentFailure(404, { detail: 'MCP is not enabled on this installation' })).toBe(
      'Connecting apps is not enabled on this installation.',
    );
  });

  it('asks to sign in again when the session was refused', () => {
    expect(describeConsentFailure(401, undefined)).toMatch(/sign in again/);
  });

  it('passes on the API reason otherwise', () => {
    expect(describeConsentFailure(422, { detail: 'scope "deploy" was not requested' })).toBe(
      'scope "deploy" was not requested',
    );
    expect(describeConsentFailure(500, 'not json')).toMatch(/HTTP 500/);
  });
});
