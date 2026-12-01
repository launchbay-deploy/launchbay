/**
 * The server's own sentence for a failed request, when there is one.
 *
 * A refusal from this API is usually a considered message — which name
 * collided, why a backend cannot be declared — and it is worth more than the
 * status line the generated client would otherwise report. Huma puts it in
 * `detail`, with per-field problems in `errors`.
 */
export async function readApiError(error: unknown, fallback = 'Request failed'): Promise<string> {
    const response = (error as { response?: Response }).response;
    if (response) {
        try {
            const body = await response.json();
            if (body?.detail) return body.detail;
            if (body?.errors?.[0]?.message) return body.errors[0].message;
        } catch {
            // Unparseable body; fall through to the error's own message.
        }
    }
    return (error as Error).message || fallback;
}
