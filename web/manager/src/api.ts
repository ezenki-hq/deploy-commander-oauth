export type AuthorizationStatus = {
  authorization_id: string;
  calling_manager_id: string;
  token_name: string;
  status: "authorized" | "expired" | "reauthorization_required";
  token_type: string;
  granted_scopes: string[];
  expires_at: string | null;
  automatic_refresh: boolean;
  next_refresh_at: string | null;
  last_refresh_at: string | null;
  last_refresh_error: string | null;
  callback_url: string;
  created_at: string;
  updated_at: string;
};
export type AuthorizationPage = { items: AuthorizationStatus[]; next_cursor: string | null };
export type AuthorizationAttempt = {
  authorization_id: string;
  status: "pending" | "succeeded" | "denied" | "failed" | "cancelled" | "superseded" | "expired";
  expires_at: string;
};
export type RemovalResult = {
  removed: boolean;
  pending_authorization_cancelled: boolean;
  revocation: string;
};

export async function api<T>(token: string, path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    ...init,
    headers: { Authorization: `Bearer ${token}`, ...(init?.headers ?? {}) },
    cache: "no-store",
  });
  if (!response.ok) {
    const data = (await response.json().catch(() => null)) as {
      error?: { message?: string };
    } | null;
    throw new Error(data?.error?.message ?? `Request failed (${response.status})`);
  }
  return response.json() as Promise<T>;
}

export async function getAllAuthorizations(
  token: string,
  signal: AbortSignal,
): Promise<AuthorizationStatus[]> {
  const items: AuthorizationStatus[] = [];
  let cursor: string | null = null;
  do {
    const query = new URLSearchParams({ limit: "100" });
    if (cursor) query.set("cursor", cursor);
    const page = await api<AuthorizationPage>(token, `/api/v1/oauth/authorizations?${query}`, {
      signal,
    });
    items.push(...page.items);
    cursor = page.next_cursor;
  } while (cursor);
  return items;
}

export function getAuthorizationAttempt(
  token: string,
  authorizationId: string,
  callingManagerId: string,
  signal: AbortSignal,
): Promise<AuthorizationAttempt> {
  const query = new URLSearchParams({ calling_manager_id: callingManagerId });
  return api(
    token,
    `/api/v1/oauth/authorization-attempts/${encodeURIComponent(authorizationId)}?${query}`,
    { signal },
  );
}
