import { RPC, type Wire } from "@ezenki/deploy-commander-installer-interface";
import { createCoreActions, type RunnerMetadata } from "@ezenki/deploy-commander-manager-sdk-core";
import { DEFAULT_CALLBACK_PORT, CALLBACK_HOST, verifyCorvoRoute } from "./corvo";

// The release publishes the server artifact at this fixed image location. It is
// deliberately an implementation constant, not an installer setting.
export const APPLICATION_IMAGE = "ezenki/deploy-commander-oauth:latest";
export const RECURRING_IMAGE = "ezenki/deploy-commander-oauth-recurring:latest";
export const MANAGER_PORT = 8080;
export const EXTENSION_PORT = 8082;
export const POSTGRES_PORT = 5432;
export const APP_RESOURCE_TYPE = "oauth";
export const APP_RESOURCE_NAME = "oauth-manager";

export function commanderConnectionOptions(extensionPort: number) {
  return {
    mode: "manager" as const,
    getRequest: () => ({
      labels: { service: "oauth-manager", purpose: "oauth-extension" },
      extension: {
        kind: "oauth",
        url: `http://${CALLBACK_HOST}:${extensionPort}/commander/extensions/oauth`,
        metadata: { contract_version: 1 },
      },
    }),
  };
}

export type DeploySettings = {
  managerId: string;
  commanderConnectionId: string;
  commanderResourceId: string;
  commanderNetwork: string;
  commanderAPIURL: string;
  corvoConnectionId: string;
  managerPort: number;
  extensionPort: number;
  callbackPort: number;
  stateTTL: string;
  allowedReturnURLs: string[];
  allowCallbackChange: boolean;
};

export type DurableResource = { id: string; metadata: Record<string, unknown> } | null;

export async function findOAuthResource(wire: Wire, managerId: string): Promise<DurableResource> {
  const caller = RPC.SetupRPCCaller(wire);
  let offset = 0;
  let total = Number.POSITIVE_INFINITY;
  const matches: Array<{ id: string; metadata: Record<string, unknown> }> = [];
  while (offset < total) {
    const page = await caller.getMyResources("oauth", false, 50, offset);
    total = page.total;
    for (const item of page.items) {
      if (item.name !== APP_RESOURCE_NAME) continue;
      const owned = await createCoreActions(wire).getMyResource(item.id);
      if (
        owned.resource.manager !== managerId ||
        owned.config.resource_type !== APP_RESOURCE_TYPE
      ) {
        throw new Error("The existing OAuth resource is not owned by this manager.");
      }
      if (!isRecord(owned.config.metadata)) throw new Error("OAuth resource metadata is invalid.");
      matches.push({ id: item.id, metadata: owned.config.metadata });
    }
    if (page.items.length === 0 && offset < total)
      throw new Error("OAuth resources could not be read completely.");
    offset += page.items.length;
  }
  if (matches.length > 1) throw new Error("More than one OAuth resource has the reserved name.");
  return matches[0] ?? null;
}

export async function verifyCommanderExtension(
  wire: Wire,
  connectionId: string,
  managerId: string,
  resourceId: string,
  extensionPort = EXTENSION_PORT,
): Promise<string> {
  const detail = await createCoreActions(wire).getConnection(connectionId);
  if (
    detail.connection.id !== connectionId ||
    detail.connection.manager !== managerId ||
    detail.connection.resource !== resourceId
  ) {
    throw new Error("Select the approved Commander connection owned by this manager.");
  }
  const metadata = detail.config.metadata as {
    extension?: { kind?: string; url?: string; metadata?: unknown };
  };
  const extension = metadata?.extension;
  if (
    extension?.kind !== "oauth" ||
    extension.url !== `http://${CALLBACK_HOST}:${extensionPort}/commander/extensions/oauth` ||
    !isRecord(extension.metadata) ||
    extension.metadata.contract_version !== 1
  ) {
    throw new Error(
      "The live Commander connection does not register the OAuth extension contract.",
    );
  }
  return detail.config.resource;
}

export async function buildDeployRun(
  wire: Wire,
  settings: DeploySettings,
  retriedConflict = false,
) {
  validateSettings(settings);
  const actions = createCoreActions(wire);
  const caller = RPC.SetupRPCCaller(wire);
  const active = await caller.getRuns({
    action: "setup",
    statuses: ["0", "1"],
    target_kind: "manager",
    target_id: settings.managerId,
    sort: "-created_at",
    limit: 25,
    offset: 0,
  });
  if (active.items.length > 0) {
    throw new Error(
      `OAuth Manager deployment run ${active.items[0].id} is still queued or running. Reopen deployment after it settles so the updated state can be reconciled.`,
    );
  }
  const durable = await findOAuthResource(wire, settings.managerId);
  const corvo = await verifyCorvoRoute(
    wire,
    settings.corvoConnectionId,
    settings.managerId,
    settings.callbackPort,
  );
  const commanderResource = await verifyCommanderExtension(
    wire,
    settings.commanderConnectionId,
    settings.managerId,
    settings.commanderResourceId,
    settings.extensionPort,
  );
  const priorOrigin = durable?.metadata.public_origin;
  if (
    typeof priorOrigin === "string" &&
    priorOrigin !== corvo.origin &&
    !settings.allowCallbackChange
  ) {
    throw new Error(
      "Changing the callback hostname requires explicit confirmation because providers must update their registered redirect URLs.",
    );
  }

  const managerSecrets = await caller.getSecretKeys("manager", settings.managerId);
  const existingKeys = new Set(managerSecrets.map(({ key }) => key));
  const runSecrets: Record<string, string> = {};
  for (const key of ["OAUTH_DB_USER", "OAUTH_DB_PASSWORD", "OAUTH_ENCRYPTION_KEY"]) {
    if (!existingKeys.has(key))
      runSecrets[key] = generateSecret(key === "OAUTH_ENCRYPTION_KEY" ? 32 : 30);
  }
  const durableSecret = (key: string) =>
    existingKeys.has(key) ? `[[secret:manager:${key}]]` : `[[secret:run:${key}]]`;
  const bootstrapWrites = Object.entries(runSecrets).map(([key]) => ({
    owner: { kind: "manager" as const },
    key,
    value: `[[secret:run:${key}]]`,
  }));
  const dbUser = durableSecret("OAUTH_DB_USER");
  const dbPassword = durableSecret("OAUTH_DB_PASSWORD");
  const databaseURL = `postgres://${dbUser}:${dbPassword}@postgres:${POSTGRES_PORT}/oauth_manager?sslmode=disable`;
  const publicCallbackBase = corvo.callbackBaseURL;

  const metadata: RunnerMetadata = {
    values_version: 1,
    services: {
      "oauth-secret-bootstrap": {
        image: APPLICATION_IMAGE,
        role: "runner",
        command: ["/oauth-server", "bootstrap"],
        save_secrets: bootstrapWrites,
        stream_output: false,
      },
      postgres: {
        image: "postgres:17",
        depends_on: ["oauth-secret-bootstrap"],
        environment: {
          POSTGRES_DB: "oauth_manager",
          POSTGRES_USER: dbUser,
          POSTGRES_PASSWORD: dbPassword,
        },
        volumes: [{ name: "oauth-postgres-data", mount_path: "/var/lib/postgresql/data" }],
        health_check: {
          test: ["CMD-SHELL", 'pg_isready -U "$POSTGRES_USER" -d "$POSTGRES_DB"'],
          interval_seconds: 5,
          timeout_seconds: 3,
          retries: 12,
          wait_timeout_seconds: 180,
          log_health_output: false,
        },
      },
      "oauth-migrate": {
        image: APPLICATION_IMAGE,
        role: "runner",
        command: ["/oauth-server", "migrate"],
        depends_on: ["postgres"],
        environment: { DATABASE_URL: databaseURL },
      },
      "oauth-server": {
        image: APPLICATION_IMAGE,
        aliases: [CALLBACK_HOST],
        command: ["/oauth-server", "serve"],
        depends_on: ["oauth-migrate"],
        connections: [
          { type: "Platform", data: { network: settings.commanderNetwork } },
          {
            type: "Connection",
            data: { resource: corvo.resourceId, connection: corvo.connectionId },
          },
        ],
        environment: {
          DATABASE_URL: databaseURL,
          OAUTH_MANAGER_ID: settings.managerId,
          OAUTH_MANAGER_PORT: String(settings.managerPort),
          OAUTH_EXTENSION_PORT: String(settings.extensionPort),
          OAUTH_CALLBACK_PORT: String(settings.callbackPort),
          OAUTH_STATE_TTL: settings.stateTTL,
          OAUTH_PUBLIC_ORIGIN: corvo.origin,
          OAUTH_ALLOWED_RETURN_URLS: settings.allowedReturnURLs.join(","),
          OAUTH_ENCRYPTION_KEY: durableSecret("OAUTH_ENCRYPTION_KEY"),
          COMMANDER_EXTENSION_SIGNING_KEY: `[[secret:connection:${commanderResource}:COMMANDER_EXTENSION_SIGNING_KEY]]`,
          COMMANDER_API_URL: settings.commanderAPIURL,
        },
        health_check: {
          test: ["CMD", "/oauth-server", "probe"],
          interval_seconds: 5,
          timeout_seconds: 3,
          retries: 12,
          wait_timeout_seconds: 180,
          log_health_output: false,
        },
        resources: [
          {
            resource_type: APP_RESOURCE_TYPE,
            name: APP_RESOURCE_NAME,
            metadata: {
              kind: "oauth",
              extension_kind: "oauth",
              contract_version: 1,
              manager_id: settings.managerId,
              public_origin: corvo.origin,
              callback_base_url: publicCallbackBase,
              corvo_connection_id: corvo.connectionId,
              corvo_resource_id: corvo.resourceId,
              commander_connection_id: settings.commanderConnectionId,
              commander_resource_id: commanderResource,
              ports: {
                manager: settings.managerPort,
                extension: settings.extensionPort,
                callback: settings.callbackPort,
              },
            },
          },
        ],
      },
      "oauth-recurring": {
        image: RECURRING_IMAGE,
        command: ["/oauth-recurring"],
        depends_on: ["oauth-migrate"],
        environment: {
          DATABASE_URL: databaseURL,
          OAUTH_RECURRING_INTERVAL: "1m",
        },
      },
    },
    service_commands: [
      {
        service: "oauth-server",
        command: ["/oauth-server", "probe-public", `${publicCallbackBase}`, settings.managerId],
      },
    ],
    redirect: { redirect: `http://${CALLBACK_HOST}:${settings.managerPort}/` },
  };

  try {
    return await actions.startRun({
      action: "setup",
      target: { kind: "manager", id: settings.managerId },
      note: "Deploy OAuth Manager with PostgreSQL, recurring token refresh, and the approved Corvo callback route.",
      metadata,
      secrets: runSecrets,
    });
  } catch (error) {
    if (!retriedConflict && isConflict(error)) return buildDeployRun(wire, settings, true);
    throw error;
  }
}

export function validateSettings(settings: DeploySettings): void {
  const ports = [settings.managerPort, settings.extensionPort, settings.callbackPort];
  if (ports.some((port) => !Number.isInteger(port) || port < 1 || port > 65535)) {
    throw new Error("Manager, extension, and callback ports must be integers between 1 and 65535.");
  }
  if (new Set(ports).size !== ports.length)
    throw new Error("The three listener ports must be distinct.");
  if (!/^\d+(s|m|h)$/.test(settings.stateTTL) || settings.allowedReturnURLs.length === 0) {
    throw new Error("Enter a state lifetime and at least one exact allowed HTTPS return URL.");
  }
  const ttlAmount = Number.parseInt(settings.stateTTL, 10);
  const ttlUnit = settings.stateTTL.slice(-1);
  const ttlMinutes = ttlAmount * (ttlUnit === "s" ? 1 / 60 : ttlUnit === "h" ? 60 : 1);
  if (ttlMinutes <= 0 || ttlMinutes > 24 * 60)
    throw new Error("OAuth state lifetime must be between 1 second and 24 hours.");
  for (const value of settings.allowedReturnURLs) {
    const url = new URL(value);
    if (url.protocol !== "https:" || url.username || url.password || url.hash) {
      throw new Error("Return URLs must be absolute HTTPS URLs without credentials or fragments.");
    }
    if (value.includes(","))
      throw new Error("Return URLs cannot contain commas because they are stored as a list.");
  }
}

function generateSecret(size: number): string {
  const bytes = crypto.getRandomValues(new Uint8Array(size));
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isConflict(value: unknown): boolean {
  return isRecord(value) && value.status === 409;
}
