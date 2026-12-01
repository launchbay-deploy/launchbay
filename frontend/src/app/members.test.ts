import { describe, expect, it } from 'vitest';
import { canAddMembers, signInStatus } from './members';

/**
 * A member is added by their email and gets in by signing in at the identity
 * provider. Nothing is sent to them, so the list is how an admin sees whether
 * they have made it in yet.
 */

const hoursAgo = (h: number) => new Date(Date.now() - h * 3600 * 1000);

describe('signInStatus', () => {
  it('says a member who has never signed in has not yet', () => {
    expect(signInStatus({})).toEqual({ signedIn: false, label: 'Not signed in yet' });
  });

  it('says when a member last signed in', () => {
    expect(signInStatus({ last_signed_in_at: hoursAgo(3) })).toEqual({
      signedIn: true,
      label: 'Last signed in 3h ago',
    });
  });
});

describe('canAddMembers', () => {
  it('offers adding members when people sign in at an identity provider', () => {
    expect(canAddMembers('oidc')).toBe(true);
  });

  it('does not in password mode, where users come from the seeder', () => {
    expect(canAddMembers('password')).toBe(false);
  });
});
