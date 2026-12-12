import assert from "node:assert/strict";
import test from "node:test";
import type { Wire } from "@ezenki/deploy-commander-installer-interface";
import { corvoSettings, verifyCorvoRoute } from "../web/installer/src/corvo.ts";
import {
  commanderConnectionOptions,
  buildDeployRun,
  verifyCommanderExtension,
  validateSettings,
  APPLICATION_IMAGE,
  MANAGER_PORT,
  EXTENSION_PORT,
} from "../web/installer/src/deployment.ts";

const managerId = "90000000-0000-4000-8000-000000000001";
const corvoConnection = "90000000-0000-4000-8000-000000000002";
const corvoResource = "90000000-0000-4000-8000-000000000003";
const commanderConnection = "90000000-0000-4000-8000-000000000005";
const commanderResource = "90000000-0000-4000-8000-000000000006";

function fakeWire(responses: Record<string, unknown>): Wire {
  return {
    sendRPC: async ({ request }: { request: string }) => ({ ok: true, result: responses[request] }),
  } as unknown as Wire;
}

test("Corvo route request restricts hostname, callback paths, upstream, and configurable port", () => {
  const settings = corvoSettings(managerId, "90000000-0000-4000-8000-000000000004", 9191);
  const route = (
    settings.request as () => {
      operationId: string;
      routing: Array<{
        value: string;
        httpRoutes: Array<{
          value: string;
          matchType: string;
          upstream: { discoveryType: string; targets: Array<{ host: string; port: number }> };
        }>;
      }>;
    }
  )();
  assert.deepEqual(route.routing[0].value, managerId);
  assert.deepEqual(
    route.routing[0].httpRoutes.map(({ matchType, value }) => `${matchType}:${value}`),
    ["exact:/oauth/callback", "prefix:/oauth/callback/"],
  );
  for (const item of route.routing[0].httpRoutes) {
    assert.equal(item.upstream.discoveryType, "dns");
    assert.deepEqual(item.upstream.targets, [{ host: "oauth-manager", port: 9191 }]);
  }
});

function corvoWire(port = 8081, extraPath = false): Wire {
  const routes = [
    {
      matchType: "exact",
      value: "/oauth/callback",
      priority: 100,
      upstream: {
        name: "oauth-manager-callback",
        scheme: "http",
        discoveryType: "dns",
        targets: [{ host: "oauth-manager", port }],
      },
    },
    {
      matchType: "prefix",
      value: "/oauth/callback/",
      priority: 100,
      upstream: {
        name: "oauth-manager-callback",
        scheme: "http",
        discoveryType: "dns",
        targets: [{ host: "oauth-manager", port }],
      },
    },
  ];
  if (extraPath)
    routes.push({
      matchType: "prefix",
      value: "/",
      priority: 1,
      upstream: {
        name: "other",
        scheme: "http",
        discoveryType: "dns",
        targets: [{ host: "oauth-manager", port }],
      },
    });
  return fakeWire({
    getConnection: {
      connection: {
        id: corvoConnection,
        manager: managerId,
        resource: corvoResource,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
        external: false,
      },
      config: {
        id: corvoConnection,
        manager: managerId,
        resource: corvoResource,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
        external: false,
        metadata: {
          corvo: {
            routing: {
              version: 1,
              baseDomains: {
                "oauth.example.test": [
                  { matchType: "exact", value: managerId, httpRoutes: routes },
                ],
              },
            },
          },
        },
      },
    },
    getResource: {
      resource: {
        id: corvoResource,
        name: "Corvo",
        type: "corvo",
        manager: managerId,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
        external: false,
      },
      config: {
        id: corvoResource,
        resource_type: "corvo",
        name: "Corvo",
        agent: "agent",
        manager: managerId,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
        external: false,
        metadata: {},
      },
    },
  });
}

test("live Corvo connection verifies and derives the approved HTTPS callback", async () => {
  const actual = await verifyCorvoRoute(corvoWire(), corvoConnection, managerId, 8081);
  assert.equal(actual.origin, `https://${managerId}.oauth.example.test`);
  assert.equal(actual.callbackBaseURL, `${actual.origin}/oauth/callback`);
  await assert.rejects(
    verifyCorvoRoute(corvoWire(8082), corvoConnection, managerId, 8081),
    /target the OAuth callback listener/,
  );
  await assert.rejects(
    verifyCorvoRoute(corvoWire(8081, true), corvoConnection, managerId, 8081),
    /only this manager's exact OAuth callback host/,
  );
});

test("Commander connection registers the extension on its own configurable port", async () => {
  const options = commanderConnectionOptions(9282);
  const request = options.getRequest();
  assert.equal(request.extension?.kind, "oauth");
  assert.equal(request.extension?.url, "http://oauth-manager:9282/commander/extensions/oauth");
  assert.equal(
    request.extension?.metadata &&
      (request.extension.metadata as { contract_version: number }).contract_version,
    1,
  );
  const connectionId = "90000000-0000-4000-8000-000000000005";
  const resourceId = "90000000-0000-4000-8000-000000000006";
  const stamp = "2026-01-01T00:00:00Z";
  const wire = fakeWire({
    getConnection: {
      connection: {
        id: connectionId,
        manager: managerId,
        resource: resourceId,
        created_at: stamp,
        updated_at: stamp,
        external: false,
      },
      config: {
        id: connectionId,
        manager: managerId,
        resource: resourceId,
        created_at: stamp,
        updated_at: stamp,
        external: false,
        metadata: { extension: request.extension },
      },
    },
  });
  assert.equal(
    await verifyCommanderExtension(wire, connectionId, managerId, resourceId, 9282),
    resourceId,
  );
  await assert.rejects(
    verifyCommanderExtension(wire, connectionId, managerId, resourceId, 8082),
    /does not register/,
  );
});

test("installer defaults are private-port constants and enforce port and URL policy", () => {
  assert.equal(APPLICATION_IMAGE, "ezenki/deploy-commander-oauth:latest");
  assert.equal(MANAGER_PORT, 8080);
  assert.equal(EXTENSION_PORT, 8082);
  const settings = {
    managerId,
    commanderConnectionId: "c",
    commanderResourceId: "r",
    commanderNetwork: "network",
    commanderAPIURL: "http://commander:6080/api/v1",
    corvoConnectionId: "c",
    managerPort: 8080,
    extensionPort: 8082,
    callbackPort: 8081,
    stateTTL: "15m",
    allowedReturnURLs: ["https://app.example.test/oauth/done"],
    allowCallbackChange: false,
  };
  assert.doesNotThrow(() => validateSettings(settings));
  assert.throws(() => validateSettings({ ...settings, callbackPort: 8082 }), /distinct/);
  assert.throws(
    () => validateSettings({ ...settings, allowedReturnURLs: ["http://app.example.test/done"] }),
    /HTTPS/,
  );
});

function deploymentWire(managerSecretKeys: string[] = []) {
  const requests: Array<{ request: string; payload: Record<string, unknown> }> = [];
  const stamp = "2026-01-01T00:00:00Z";
  const corvoRoutes = [
    {
      matchType: "exact",
      value: "/oauth/callback",
      priority: 100,
      upstream: {
        name: "oauth-manager-callback",
        scheme: "http",
        discoveryType: "dns",
        targets: [{ host: "oauth-manager", port: 8181 }],
      },
    },
    {
      matchType: "prefix",
      value: "/oauth/callback/",
      priority: 100,
      upstream: {
        name: "oauth-manager-callback",
        scheme: "http",
        discoveryType: "dns",
        targets: [{ host: "oauth-manager", port: 8181 }],
      },
    },
  ];
  const corvoDetail = {
    connection: {
      id: corvoConnection,
      manager: managerId,
      resource: corvoResource,
      created_at: stamp,
      updated_at: stamp,
      external: false,
    },
    config: {
      id: corvoConnection,
      manager: managerId,
      resource: corvoResource,
      created_at: stamp,
      updated_at: stamp,
      external: false,
      metadata: {
        corvo: {
          routing: {
            version: 1,
            baseDomains: {
              "oauth.example.test": [
                { matchType: "exact", value: managerId, httpRoutes: corvoRoutes },
              ],
            },
          },
        },
      },
    },
  };
  const commanderDetail = {
    connection: {
      id: commanderConnection,
      manager: managerId,
      resource: commanderResource,
      created_at: stamp,
      updated_at: stamp,
      external: false,
    },
    config: {
      id: commanderConnection,
      manager: managerId,
      resource: commanderResource,
      created_at: stamp,
      updated_at: stamp,
      external: false,
      metadata: {
        extension: {
          kind: "oauth",
          url: "http://oauth-manager:8282/commander/extensions/oauth",
          metadata: { contract_version: 1 },
        },
      },
    },
  };
  const wire = {
    sendRPC: async ({
      request,
      payload = {},
    }: {
      request: string;
      payload?: Record<string, unknown>;
    }) => {
      requests.push({ request, payload });
      switch (request) {
        case "getRuns":
          return { ok: true, result: { items: [], limit: 25, offset: 0, total: 0 } };
        case "getMyResources":
          return { ok: true, result: { items: [], limit: 50, offset: 0, total: 0 } };
        case "getConnection":
          return {
            ok: true,
            result: payload.id === corvoConnection ? corvoDetail : commanderDetail,
          };
        case "getResource":
          return {
            ok: true,
            result: {
              resource: {
                id: corvoResource,
                name: "Corvo",
                type: "corvo",
                manager: "corvo-manager",
                created_at: stamp,
                updated_at: stamp,
                external: false,
              },
              config: {
                id: corvoResource,
                resource_type: "corvo",
                name: "Corvo",
                agent: "agent",
                manager: "corvo-manager",
                created_at: stamp,
                updated_at: stamp,
                external: false,
                metadata: {},
              },
            },
          };
        case "getSecretKeys":
          return { ok: true, result: managerSecretKeys.map((key) => ({ key })) };
        case "start":
          return { ok: true, result: { id: "run-id", queued_at: stamp, status: 0 } };
        default:
          return { ok: false, error: { message: `Unexpected RPC request: ${request}` } };
      }
    },
  } as unknown as Wire;
  return { wire, requests };
}

function deploymentSettings() {
  return {
    managerId,
    commanderConnectionId: commanderConnection,
    commanderResourceId: commanderResource,
    commanderNetwork: "private-network",
    commanderAPIURL: "http://commander:6080/api/v1",
    corvoConnectionId: corvoConnection,
    managerPort: 8180,
    extensionPort: 8282,
    callbackPort: 8181,
    stateTTL: "15m",
    allowedReturnURLs: ["https://app.example.test/oauth/complete"],
    allowCallbackChange: false,
  };
}

test("deployment plan pins the three listener ports, one default queue, secret bootstrap, persistence, and callback probe", async () => {
  const { wire, requests } = deploymentWire();
  await buildDeployRun(wire, deploymentSettings());
  const start = requests.find(({ request }) => request === "start");
  assert.ok(start);
  assert.equal(start.payload.runner, "ezenki/deploy-commander-runner:latest");
  assert.equal(start.payload.sub_queue, undefined);
  const metadata = start.payload.metadata as {
    services: Record<
      string,
      {
        image: string;
        command?: string[];
        role?: string;
        depends_on?: string[];
        environment?: Record<string, string>;
        volumes?: Array<{ name: string }>;
        save_secrets?: unknown[];
      }
    >;
    service_commands: Array<{ command: string[] }>;
    redirect: { redirect: string };
  };
  assert.equal(
    metadata.services["oauth-secret-bootstrap"].image,
    "ezenki/deploy-commander-oauth:latest",
  );
  assert.equal(metadata.services["oauth-migrate"].image, "ezenki/deploy-commander-oauth:latest");
  assert.equal(metadata.services["oauth-server"].image, "ezenki/deploy-commander-oauth:latest");
  assert.equal(
    metadata.services["oauth-recurring"].image,
    "ezenki/deploy-commander-oauth-recurring:latest",
  );
  assert.equal(metadata.services["oauth-migrate"].role, "runner");
  assert.deepEqual(metadata.services["oauth-migrate"].depends_on, ["postgres"]);
  assert.deepEqual(metadata.services["oauth-server"].command, ["/oauth-server", "serve"]);
  assert.deepEqual(metadata.services["oauth-recurring"].command, ["/oauth-recurring"]);
  assert.deepEqual(metadata.services["oauth-server"].depends_on, ["oauth-migrate"]);
  assert.deepEqual(metadata.services["oauth-recurring"].depends_on, ["oauth-migrate"]);
  assert.equal(metadata.services["oauth-server"].environment?.OAUTH_MANAGER_PORT, "8180");
  assert.equal(metadata.services["oauth-server"].environment?.OAUTH_EXTENSION_PORT, "8282");
  assert.equal(metadata.services["oauth-server"].environment?.OAUTH_CALLBACK_PORT, "8181");
  assert.equal(
    metadata.services["oauth-server"].environment?.COMMANDER_EXTENSION_SIGNING_KEY,
    `[[secret:connection:${commanderResource}:COMMANDER_EXTENSION_SIGNING_KEY]]`,
  );
  assert.equal(metadata.services.postgres.volumes?.[0].name, "oauth-postgres-data");
  assert.ok(
    metadata.services["oauth-secret-bootstrap"].save_secrets &&
      metadata.services["oauth-secret-bootstrap"].save_secrets.length === 3,
  );
  assert.deepEqual(metadata.service_commands[0].command, [
    "/oauth-server",
    "probe-public",
    "https://" + managerId + ".oauth.example.test/oauth/callback",
    managerId,
  ]);
  assert.equal(metadata.redirect.redirect, "http://oauth-manager:8180/");
});

test("deployment reuses durable secrets and blocks while a previous setup is active", async () => {
  const names = ["OAUTH_DB_USER", "OAUTH_DB_PASSWORD", "OAUTH_ENCRYPTION_KEY"];
  const { wire, requests } = deploymentWire(names);
  await buildDeployRun(wire, deploymentSettings());
  const start = requests.find(({ request }) => request === "start")!;
  const metadata = start.payload.metadata as {
    services: Record<string, { save_secrets?: unknown[]; environment?: Record<string, string> }>;
  };
  assert.equal(metadata.services["oauth-secret-bootstrap"].save_secrets?.length, 0);
  assert.equal(
    metadata.services["oauth-server"].environment?.OAUTH_ENCRYPTION_KEY,
    "[[secret:manager:OAUTH_ENCRYPTION_KEY]]",
  );

  const blocked = deploymentWire();
  blocked.requests.length = 0;
  const original = blocked.wire.sendRPC;
  blocked.wire.sendRPC = (async ({
    request,
    payload = {},
  }: {
    request: string;
    payload?: Record<string, unknown>;
  }) =>
    request === "getRuns"
      ? { ok: true, result: { items: [{ id: "active-run" }], limit: 25, offset: 0, total: 1 } }
      : original({ request, payload })) as Wire["sendRPC"];
  await assert.rejects(
    buildDeployRun(blocked.wire, deploymentSettings()),
    /still queued or running/,
  );
  assert.equal(
    blocked.requests.some(({ request }) => request === "getSecretKeys" || request === "start"),
    false,
  );
});

test("deployment conflict refreshes live state and rebuilds the plan once", async () => {
  const { wire, requests } = deploymentWire();
  const send = wire.sendRPC;
  let starts = 0;
  wire.sendRPC = (async ({
    request,
    payload = {},
  }: {
    request: string;
    payload?: Record<string, unknown>;
  }) => {
    if (request === "start" && starts++ === 0)
      return { ok: false, error: { status: 409, message: "queue conflict" } };
    return send({ request, payload });
  }) as Wire["sendRPC"];
  await buildDeployRun(wire, deploymentSettings());
  assert.equal(starts, 2);
  assert.equal(requests.filter(({ request }) => request === "getRuns").length, 2);
  assert.equal(requests.filter(({ request }) => request === "start").length, 1);
});
