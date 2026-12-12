import { RPC, type Wire } from "@ezenki/deploy-commander-installer-interface";
import { createCoreActions } from "@ezenki/deploy-commander-manager-sdk-core";

export const DEFAULT_CALLBACK_PORT = 8081;
export const CALLBACK_HOST = "oauth-manager";

export function corvoSettings(
  managerId: string,
  operationId: string,
  callbackPort = DEFAULT_CALLBACK_PORT,
  resourceId?: string,
) {
  return {
    title: "Public OAuth callback route",
    description: "Create one stable HTTPS callback route through Corvo for OAuth providers.",
    maxConnections: 1,
    autoSelectSingleConnection: true,
    ...(resourceId ? { resourceId } : {}),
    request: () => ({
      operationId,
      labels: { service: "oauth-manager", purpose: "oauth-callback" },
      routing: [
        {
          matchType: "exact" as const,
          value: managerId,
          priority: 100,
          httpRoutes: [
            {
              matchType: "exact" as const,
              value: "/oauth/callback",
              priority: 100,
              upstream: {
                name: "oauth-manager-callback",
                scheme: "http" as const,
                discoveryType: "dns" as const,
                targets: [{ host: CALLBACK_HOST, port: callbackPort }],
              },
            },
            {
              matchType: "prefix" as const,
              value: "/oauth/callback/",
              priority: 100,
              upstream: {
                name: "oauth-manager-callback",
                scheme: "http" as const,
                discoveryType: "dns" as const,
                targets: [{ host: CALLBACK_HOST, port: callbackPort }],
              },
            },
          ],
        },
      ],
    }),
  };
}

export type VerifiedCorvoRoute = {
  connectionId: string;
  resourceId: string;
  origin: string;
  callbackBaseURL: string;
};

export async function verifyCorvoRoute(
  wire: Wire,
  connectionId: string,
  managerId: string,
  callbackPort = DEFAULT_CALLBACK_PORT,
): Promise<VerifiedCorvoRoute> {
  const actions = createCoreActions(wire);
  const caller = RPC.SetupCheckedRPCCaller(wire);
  const detail = await actions.getConnection(connectionId);
  if (detail.connection.id !== connectionId || detail.connection.manager !== managerId) {
    throw new Error("Select a Corvo connection owned by this manager.");
  }
  const resource = await caller.getResource(detail.connection.resource);
  if (
    resource.resource.id !== detail.connection.resource ||
    resource.resource.type.toLowerCase() !== "corvo" ||
    resource.resource.external ||
    !resource.config ||
    resource.config.resource_type.toLowerCase() !== "corvo"
  ) {
    throw new Error("The selected connection does not target an internal Corvo resource.");
  }
  const metadata = detail.config.metadata as {
    corvo?: { routing?: { version?: number; baseDomains?: unknown } };
  };
  const routing = metadata?.corvo?.routing;
  if (routing?.version !== 1 || !routing.baseDomains || typeof routing.baseDomains !== "object") {
    throw new Error("The selected Corvo connection has no supported live route.");
  }
  const domains = Object.entries(routing.baseDomains as Record<string, unknown>);
  if (domains.length !== 1)
    throw new Error("The OAuth callback route must use one Corvo base domain.");
  const [domain, hostRules] = domains[0];
  if (
    !isDomain(domain) ||
    domain !== domain.toLowerCase() ||
    !Array.isArray(hostRules) ||
    hostRules.length !== 1
  ) {
    throw new Error("The selected Corvo route has unexpected hosts or base domains.");
  }
  const host = hostRules[0] as {
    matchType?: string;
    value?: string;
    httpRoutes?: Array<{
      matchType?: string;
      value?: string;
      upstream?: {
        scheme?: string;
        discoveryType?: string;
        targets?: Array<{ host?: string; port?: number }>;
      };
    }>;
  };
  if (host.matchType !== "exact" || host.value !== managerId || host.httpRoutes?.length !== 2) {
    throw new Error("Corvo must route only this manager's exact OAuth callback host.");
  }
  const expected = new Map([
    ["exact:/oauth/callback", false],
    ["prefix:/oauth/callback/", false],
  ]);
  for (const route of host.httpRoutes) {
    const key = `${route.matchType}:${route.value}`;
    if (!expected.has(key) || expected.get(key)) {
      throw new Error("Corvo callback paths do not match the required exact and prefix routes.");
    }
    const targets = route.upstream?.targets ?? [];
    if (
      route.upstream?.scheme !== "http" ||
      route.upstream.discoveryType !== "dns" ||
      targets.length !== 1 ||
      targets[0].host !== CALLBACK_HOST ||
      targets[0].port !== callbackPort
    ) {
      throw new Error("Corvo callback traffic must target the OAuth callback listener only.");
    }
    expected.set(key, true);
  }
  if ([...expected.values()].some((found) => !found)) {
    throw new Error("Corvo callback routing is incomplete.");
  }
  const origin = `https://${managerId}.${domain}`;
  return {
    connectionId,
    resourceId: detail.connection.resource,
    origin,
    callbackBaseURL: `${origin}/oauth/callback`,
  };
}

function isDomain(value: string): boolean {
  return (
    value.length <= 253 &&
    value
      .split(".")
      .every(
        (label) =>
          label.length > 0 &&
          label.length <= 63 &&
          /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/i.test(label),
      )
  );
}
