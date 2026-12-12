# PostgreSQL connection block integration guide

Mount `PostgresConnectionBlock` in a Deploy Commander manager that consumes a PostgreSQL resource owned by another manager. The block discovers eligible resources, lists connections owned by the consumer, and opens the PostgreSQL owner's approval interface when the user requests a new connection. It gives the consuming manager a selected connection ID to use during deployment.

## Install the adapter

Deploy the PostgreSQL owner manager and install PostgreSQL through it. Open the consuming manager inside Deploy Commander with access to that owner's `postgres` resource. Pass the consuming manager's active installer-interface `Wire` to the block. The manager that creates the wire owns its lifetime and calls `wire.end()` on teardown. [Embedded wire setup in the React test manager](../postgres-connection-test-manager/src/App.tsx)

Choose the adapter for your existing app. Each adapter depends on the shared connection core. Use Manager SDK core and the matching framework SDK at `^1.0.0`, and installer interface at `^0.8.1`.

| Framework | Supported version                                  | Adapter package                                        |
| --------- | -------------------------------------------------- | ------------------------------------------------------ |
| React     | `^19.0.0`                                          | `@ezenki/deploy-commander-postgres-connection-react`   |
| Vue       | `^3.5.0`                                           | `@ezenki/deploy-commander-postgres-connection-vue`     |
| Svelte    | `>=5.20.0`                                         | `@ezenki/deploy-commander-postgres-connection-svelte`  |
| Angular   | `@angular/core` and `@angular/common` at `^21.0.0` | `@ezenki/deploy-commander-postgres-connection-angular` |

From an existing app, install the published packages using the appropriate framework suffix. This example uses React.

```sh
framework=react
npm install \
  "@ezenki/deploy-commander-postgres-connection-${framework}" \
  "@ezenki/deploy-commander-manager-sdk-${framework}@^1.0.0" \
  '@ezenki/deploy-commander-manager-sdk-core@^1.0.0' \
  '@ezenki/deploy-commander-installer-interface@^0.8.1'
```

## Bind the selection

Initialize `PostgresConnectionBlockData` with `{ connectionIds: [] }` or hydrate it from your manager's saved configuration. Feed the value emitted by the block back into `data` and persist it with the manager's configuration when the selection should survive a reload. The type uses `readonly string[]` and the picker supports one selection. Read `data.connectionIds[0]` when you need the selected ID.

By default, the block discovers accessible, non-external resources with both type and name `postgres` owned by another manager. Pass `resourceId` to pin discovery to a specific PostgreSQL resource UUID. A sole eligible connection can be selected automatically. **Remove** clears the selection. The provisioned connection stays available for reselection.

All examples below use the default owner-configured request flow. Import the matching SDK stylesheet once in the app's global entry point, or use the import as shown.

### React

```tsx
import { useState } from 'react';
import type { Wire } from '@ezenki/deploy-commander-installer-interface';
import '@ezenki/deploy-commander-manager-sdk-react/styles.css';
import {
  PostgresConnectionBlock,
  type PostgresConnectionBlockData,
} from '@ezenki/deploy-commander-postgres-connection-react';

export function DatabaseSettings({ wire }: { wire: Wire }) {
  const [data, setData] = useState<PostgresConnectionBlockData>({ connectionIds: [] });
  return <PostgresConnectionBlock wire={wire} data={data} onDataChange={setData} />;
}
```

### Vue

```vue
<script setup lang="ts">
import { ref } from 'vue';
import type { Wire } from '@ezenki/deploy-commander-installer-interface';
import '@ezenki/deploy-commander-manager-sdk-vue/styles.css';
import {
  PostgresConnectionBlock,
  type PostgresConnectionBlockData,
} from '@ezenki/deploy-commander-postgres-connection-vue';

defineProps<{ wire: Wire }>();
const data = ref<PostgresConnectionBlockData>({ connectionIds: [] });
</script>

<template>
  <PostgresConnectionBlock :wire="wire" :data="data" @data-change="data = $event" />
</template>
```

### Svelte

```svelte
<script lang="ts">
  import type { Wire } from '@ezenki/deploy-commander-installer-interface';
  import '@ezenki/deploy-commander-manager-sdk-svelte/styles.css';
  import {
    PostgresConnectionBlock,
    type PostgresConnectionBlockData,
  } from '@ezenki/deploy-commander-postgres-connection-svelte';

  let { wire }: { wire: Wire } = $props();
  let data = $state<PostgresConnectionBlockData>({ connectionIds: [] });
</script>

<PostgresConnectionBlock {wire} {data} onDataChange={(next) => (data = next)} />
```

### Angular

```ts
import { Component, Input } from '@angular/core';
import type { Wire } from '@ezenki/deploy-commander-installer-interface';
import '@ezenki/deploy-commander-manager-sdk-angular/styles.css';
import {
  PostgresConnectionBlock,
  type PostgresConnectionBlockData,
} from '@ezenki/deploy-commander-postgres-connection-angular';

@Component({
  selector: 'app-database-settings',
  standalone: true,
  imports: [PostgresConnectionBlock],
  template: `
    <dc-postgres-connection-block [wire]="wire" [data]="data" (dataChange)="data = $event" />
  `,
})
export class DatabaseSettingsComponent {
  @Input({ required: true }) wire!: Wire;
  data: PostgresConnectionBlockData = { connectionIds: [] };
}
```

## Choose where users enter creation settings

| Flow             | `request` prop                | What the user sees                                                                                                                                                                        |
| ---------------- | ----------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Owner-configured | Omit `request` and `settings` | The PostgreSQL owner asks for access settings and approval.                                                                                                                               |
| Inline prompt    | `"prompt"`                    | The block shows **Database** and **Username (optional)**. **Create PostgreSQL connection** is disabled until there is a database name, then submits the values to the owner for approval. |
| Manager-supplied | `{ database: 'orders' }`      | The block sends the manager's database request to the owner for approval.                                                                                                                 |

Pass `request="prompt"` in any adapter. To pass a request object, use `request={request}` in React, `:request="request"` in Vue, `{request}` in Svelte, or `[request]="request"` in Angular. The request object has a required `database` and optional `username` and `labels` (`Record<string, string>`). Use application-specific labels and leave `postgres.*` labels to the owner. The legacy `settings={{ mode: 'simple', database: 'orders' }}` contract remains available as a prop. Use `request` for new integrations. It takes precedence over `settings`.

Every creation flow uses the owner's `create-connection` action. The default sends `{ action: 'create-connection', resource }`. Both named database flows add `scope: 'database'`, `operation: 'create'`, and `database`, with `username` and `labels` as optional top-level fields. Omit `username` for an owner-generated login. To request an exact login such as `orders_app`, deploy the owner version that supports top-level `username` before enabling it in the consumer. Exact logins are supported for database creation. An unmanaged role with the same name or a role claimed by another logical connection causes a conflict. [Owner request validation](../postgres-interface/src/domain/requests.ts)

The block verifies a successful `{ connection }` result against the current consumer's authorized connections on the selected resource before emitting the selected ID. An owner cancellation (status `499`) leaves the selection as it was. The inline prompt clears its draft when it submits, so users re-enter the values on a retry.

## Use the selection during deployment

On Deploy, require a selected ID and read the live connection with `createCoreActions(wire).getConnection(connectionId)` from `@ezenki/deploy-commander-manager-sdk-core`. Verify that the returned ID matches the selection, that `connection.manager` is your consuming manager, and that `connection.resource` points to an eligible PostgreSQL resource. If you pinned the block, require the resource UUID to match the pin. Read `host`, `port`, `database`, and the declared `USERNAME` and `PASSWORD` secret keys from `config.metadata` and require all of them. Use the returned database name, since the owner's approval determines the connection's actual access.

For each consuming service, pass both IDs in a runner `Connection` reference. The runner attaches the service to the PostgreSQL resource network and resolves the credential references with `values_version: 1`. This example uses the current installer's private `postgres:5432` endpoint and libpq environment variables. Substitute the live metadata and IDs in your own plan. The installer uses `sslmode=disable` on that private network.

```json
{
  "values_version": 1,
  "services": {
    "app": {
      "image": "example/app:latest",
      "connections": [
        {
          "type": "Connection",
          "data": {
            "resource": "11111111-1111-1111-1111-111111111111",
            "connection": "22222222-2222-2222-2222-222222222222"
          }
        }
      ],
      "environment": {
        "PGHOST": "postgres",
        "PGPORT": "5432",
        "PGDATABASE": "orders",
        "PGUSER": "[[secret:connection:22222222-2222-2222-2222-222222222222:USERNAME]]",
        "PGPASSWORD": "[[secret:connection:22222222-2222-2222-2222-222222222222:PASSWORD]]",
        "PGSSLMODE": "disable"
      }
    }
  }
}
```

Pass the plan to a runner that supports connection references and values interpolation. Keep credentials in runner secret references and persist the selection as IDs. [Deploy Commander runner interface guide](../docs/integrations/DEPLOY_COMMANDER_RUNNER_INTERFACE_GUIDE.md)

## Use the shared core directly

For a custom UI, install `@ezenki/deploy-commander-postgres-connection-core` and use `createPostgresConnectionBlockController(onStateChange)`. Call `configure({ wire, data, onDataChange, resourceId })` with the current inputs, use `chooseResource(id)`, `select(id)`, and `remove(id)` for the picker, and call `dispose()` on teardown. Call `create()` to let the owner collect settings, or `create({ database: 'orders' })` to send a named database request. Render your own prompt if you want to collect those values inline. [Core API](connection-core/src/index.ts)

## Verify your integration

Run the workspace build and tests from the repository root.

```sh
npm ci --prefix packages
npm run build --prefix packages
npm test --prefix packages
```

The React test manager uses local packages so you can try them before publishing. Open your consumer in Deploy Commander, confirm resource discovery and selection restoration, and exercise each create flow you expose. Approve a request and check that the ID feeds back to `data`. Cancel a request and confirm the selection stays as it was. Remove and reselect a connection, then deploy a service using it to verify network attachment and credential resolution. [Run the React test manager](../postgres-connection-test-manager/README.md)
