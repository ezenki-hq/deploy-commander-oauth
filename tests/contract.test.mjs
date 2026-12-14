import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { parse } from "yaml";
import test from "node:test";

const openapiPath = new URL(
  "../docs/superpowers/specs/2026-12-12-oauth-manager.openapi.yaml",
  import.meta.url,
);

test("OpenAPI assigns manager, extension, and callback paths to separate listeners", async () => {
  const document = await readFile(openapiPath, "utf8");
  assert.match(document, /\/api\/v1\/oauth\/config:/);
  assert.match(document, /\/api\/v1\/oauth\/authorization-attempts\/\{authorization_id\}:/);
  assert.match(document, /\/commander\/extensions\/oauth:/);
  assert.match(document, /\/oauth\/callback\/return\/\{binding\}:/);
  assert.equal((document.match(/url: http:\/\/oauth-manager\.internal:8080/g) ?? []).length, 6);
  assert.equal((document.match(/url: http:\/\/oauth-manager\.internal:8082/g) ?? []).length, 1);
  assert.equal((document.match(/url: https:\/\/\{callback_host\}/g) ?? []).length, 3);
});

test("OpenAPI declares every required extension operation", async () => {
  const document = await readFile(openapiPath, "utf8");
  for (const operation of [
    "get_authorization_url",
    "get_token",
    "get_token_status",
    "list_tokens",
    "cancel_authorization",
    "remove_token",
  ]) {
    assert.match(document, new RegExp(`const: ${operation}|enum: \\[[^\\]]*${operation}`));
  }
});

test("contract fixtures match the initiation, list, error, and management response schemas", async () => {
  const document = parse(await readFile(openapiPath, "utf8"));
  const readFixture = async (name) =>
    JSON.parse(await readFile(new URL(`./fixtures/${name}.json`, import.meta.url), "utf8"));
  const requiredFields = (name, value) => {
    const schema = document.components.schemas[name];
    for (const field of schema.required) {
      assert.ok(Object.hasOwn(value, field), `${name} is missing ${field}`);
    }
  };

  const authorizationStart = await readFixture("authorization-start");
  requiredFields("AuthorizationStart", authorizationStart);
  assert.match(authorizationStart.callback_url, /^https:\/\//);

  const authorizationList = await readFixture("authorization-list");
  requiredFields("AuthorizationPage", authorizationList);
  requiredFields("AuthorizationStatus", authorizationList.items[0]);
  assert.equal(authorizationList.items[0].token_name, "github");

  const error = await readFixture("api-error");
  requiredFields("ErrorResponse", error);
  assert.ok(Object.hasOwn(error.error, "code"));
  assert.ok(Object.hasOwn(error.error, "message"));
  assert.equal(error.error.code, "unauthenticated");

  const removal = await readFixture("removal-result");
  requiredFields("RemovalResult", removal);
  assert.equal(removal.removed, true);

  const managerOperation = document.paths["/api/v1/oauth/authorizations/{authorization_id}"].delete;
  assert.deepEqual(managerOperation.security, [{ ManagerBearer: [] }]);
});
