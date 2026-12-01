import { ResponseError } from '../generated/src/runtime';

/** The HTTP status a failed API call answered with, or undefined when it never got an answer. */
export function responseStatus(err: unknown): number | undefined {
  return err instanceof ResponseError ? err.response.status : undefined;
}

/**
 * The message a failed API call's body gives, falling back to the error's own.
 * The API answers errors as problem details, whose `detail` says what went
 * wrong in words meant for the person who asked.
 */
export async function responseDetail(err: unknown): Promise<string> {
  if (err instanceof ResponseError) {
    try {
      const body = await err.response.clone().json();
      if (typeof body?.detail === 'string' && body.detail) return body.detail;
    } catch {
      // Not JSON; the status line is all there is.
    }
    return `${err.response.status} ${err.response.statusText}`.trim();
  }
  return err instanceof Error ? err.message : String(err);
}

/**
 * The problems a refusal lists one by one, by their messages: Huma's `errors`,
 * such as everything standing in the way of changing a dimension's type.
 * Empty when it lists none.
 */
export async function responseProblems(err: unknown): Promise<string[]> {
  return (await responseLocatedProblems(err)).map((p) => p.message);
}

/** A problem a refusal lists, and where in the request it is, such as `body.deployment_requirements.rules[0].name`. */
export interface LocatedProblem {
  message: string;
  location: string;
}

/** The problems a refusal lists one by one, each with its location ('' when the API gave none). */
export async function responseLocatedProblems(err: unknown): Promise<LocatedProblem[]> {
  if (!(err instanceof ResponseError)) return [];
  try {
    const body = await err.response.clone().json();
    return (body?.errors ?? [])
      .filter((e: { message?: unknown }) => typeof e?.message === 'string' && e.message !== '')
      .map((e: { message: string; location?: unknown }) => ({
        message: e.message,
        location: typeof e.location === 'string' ? e.location : '',
      }));
  } catch {
    return [];
  }
}
