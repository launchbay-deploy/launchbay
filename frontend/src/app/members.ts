import type { UserListResponseModel } from '../generated/src/models';
import type { AuthContextValue } from '../auth/AuthContext';
import { timeAgo } from '../utils/datetime';

type Member = Pick<UserListResponseModel, 'last_signed_in_at'>;

export interface SignInStatus {
  signedIn: boolean;
  label: string;
}

/**
 * Whether a member has made it in yet. A member is added by their email and
 * nothing is sent to them, so until their first sign-in at the identity
 * provider this is the only sign that they have.
 */
export function signInStatus(member: Member): SignInStatus {
  if (!member.last_signed_in_at) {
    return { signedIn: false, label: 'Not signed in yet' };
  }
  return { signedIn: true, label: `Last signed in ${timeAgo(member.last_signed_in_at)}` };
}

/**
 * Whether the members page offers adding someone. Only with an identity
 * provider: password sign-in is for development, its users come from the
 * seeder, and nothing in launchbay sets a password (see the 2026-11 addendum
 * to adr/authentication/oidc-sign-in.md).
 */
export function canAddMembers(signInMethod: AuthContextValue['signInMethod']): boolean {
  return signInMethod === 'oidc';
}
