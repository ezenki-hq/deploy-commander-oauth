# Integrate Corvo connection blocks

Use a Corvo connection block in a Deploy Commander manager that needs a routing
connection to an existing Corvo deployment. The block discovers accessible
internal Corvo resources and shows connections owned by the consuming manager.
When the operator creates a connection, the block opens the selected resource
owner’s Corvo interface. Corvo shows the routing plan and asks the operator to
approve it. The block adds the new connection to the selection after confirming
it appears in the manager’s authorized connections.

## 1. Install the adapter for your framework

Run the matching install command in your manager project once version `1.0.0`
is available in your npm registry. Keep the listed framework peers installed in
the manager. Each adapter uses the same settings and routing types.

| Framework | Install command                                      | Framework peers                                    |
| --------- | ---------------------------------------------------- | -------------------------------------------------- |
| React     | `npm install @ezenki/corvo-connection-react@1.0.0`   | `react@^19.0.0`                                    |
| Vue       | `npm install @ezenki/corvo-connection-vue@1.0.0`     | `vue@^3.5.0`                                       |
| Svelte    | `npm install @ezenki/corvo-connection-svelte@1.0.0`  | `svelte@>=5.20.0`                                  |
| Angular   | `npm install @ezenki/corvo-connection-angular@1.0.0` | `@angular/core@^21.0.0`, `@angular/common@^21.0.0` |

The four adapters also share these Deploy Commander peers:

```sh
npm install '@ezenki/deploy-commander-installer-interface@^0.8.1' \
  '@ezenki/deploy-commander-manager-sdk-core@^1.0.0'
```

Use the `Wire` from your embedded manager interface. If your manager owns the
wire, create it at the interface entry point and call `wire.end()` when that
interface closes. Pass the active wire into the block and load the adapter’s
exported `styles.css` once. See the [manager SDK guide](MANAGER_SDK_USAGE.md#1-install-the-packages-and-set-up-the-wire)
and the [standalone React test manager](../../corvo-connection-test-manager/README.md)
for host setup and an example using a local adapter folder.

## 2. Choose who supplies the routing

Set exactly one of `request`, `routingEditor`, or `form`. The other settings
control resource discovery, selection, and optional reuse.

| Setting         | When to use it                                                                                                                                       |
| --------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `request`       | The manager already has the complete route. The block shows resource and connection selection and **Create connection** without route editor fields. |
| `routingEditor` | The block should render a configurable editor for domain groups or host rules, HTTP paths, and upstream targets.                                     |
| `form`          | The block should render a compact form with a base domain for named routing and an upstream host and port.                                           |
| `reuseExisting` | Add an action for selecting existing routes in Corvo alongside any of the three creation modes.                                                      |

### Manager supplies the complete request

Save this example as `corvo-settings.ts` next to the component that uses it.
Import `CorvoConnectionSettings` from the adapter installed in your project.

```ts
import type { CorvoConnectionSettings } from "@ezenki/corvo-connection-react";

export const settings: CorvoConnectionSettings = {
  title: "Catalog routing",
  maxConnections: 1,
  request: {
    labels: { service: "catalog" },
    routing: [
      {
        matchType: "prefix",
        value: "api",
        httpRoutes: [
          {
            matchType: "prefix",
            value: "/v1",
            upstream: {
              name: "catalog-api",
              scheme: "http",
              discoveryType: "dns",
              targets: [{ host: "catalog.internal", port: 8080 }],
            },
          },
        ],
      },
    ],
  },
};
```

An array of host rules gives the operator a base domain picker inside Corvo
during approval. To supply a base domain from the manager, use named routing
with an object such as `{ 'example.com': hostRules }`. Use an exact host rule
with `value: ''` for the bare base domain. Replace `catalog.internal` with an
upstream Corvo can reach. `scheme: 'http'` makes the upstream hop plain HTTP
regardless of the target port. The selected hostname still needs DNS pointing
to the deployed Corvo proxy. [Routing metadata](../../CORVO_MANAGER_INTEGRATION_GUIDE.md#commands-and-metadata),
[DNS requirements](../../CORVO_MANAGER_INTEGRATION_GUIDE.md#important-prerequisite-dns-is-separate)

When routing depends on the selected resource, supply a function as `request`.
It receives the public `ResourceSummary` and can return a request or a promise
of one. The block provides the `create-connection` action and calls the resource
owner. An optional `operationId` belongs to one logical create operation. If
you supply a UUID, persist it for retries of that operation and generate a new
one for a distinct request. [Retry and failure behavior](../../CORVO_MANAGER_INTEGRATION_GUIDE.md#retry-and-failure-behavior)

### The block collects routing inputs

Choose `routingEditor.kind: 'named'` for explicit domain groups or `'unnamed'`
for host rules whose base domain is chosen in Corvo. Give each domain, host
rule, path, and target a stable `id`. Use `input` for editable fields, `choice`
for a list of allowed values, `fixed` for a visible read-only value, and
`hidden` for a value supplied by the manager and omitted from the editor and
summary. Supply the required value for every hidden field. Add and remove
controls use the corresponding `allowAdd*` and `allowRemove*` flags. Supply a
matching template in `defaults` for each collection users can add to. The block
validates the complete draft before opening Corvo. [Full routing editor example](CREATE_CONNECTION_BLOCK.md#configure-a-routing-editor)

For a compact form, choose `form.kind: 'named'` or `'unnamed'`. In a named form,
`fields: ['baseDomain', 'upstreamHost']` and `values: { upstreamPort: 8080 }`
show the domain and host while taking the port from the manager. The unnamed
form exposes the upstream host and port and leaves the domain to Corvo. Omit
`fields` to show all inputs for that kind. Both compact forms route the bare base
domain and path prefix `/` to an HTTP upstream using DNS discovery. Use static
discovery when the upstream targets are literal IP addresses.
[Compact form example](CREATE_CONNECTION_BLOCK.md#let-the-block-render-the-routing-form)

### Reuse routes already in Corvo

Set `reuseExisting: {}` to enable **Use existing Corvo routes**. To preselect
routes, set `reuseExisting.routeIdsByResource` to a map from Corvo resource
UUIDs to arrays of route UUIDs. Corvo loads and validates the routes for the
selected resource and handles approval. Enable this action with a Corvo
deployment that supports `reuse-existing-routes`. [Reuse settings and behavior](CREATE_CONNECTION_BLOCK.md#reuse-existing-corvo-routes)

## 3. Mount the block and manage selection

Each example receives a live `wire` from its parent and uses the settings above.
Pass your current `connectionIds` array and update it when the block emits a
change. Set `settings.resourceId` to pin a known resource or
`settings.corvoManagerId` to filter by owner. Omit both to let the operator
choose from all accessible internal Corvo resources. `maxConnections`
defaults to `1`. Set `autoSelectSingleConnection: true` to select an eligible
connection automatically when it is the only available choice.

### React

```tsx
import { useState } from "react";
import type { Wire } from "@ezenki/deploy-commander-installer-interface";
import { CorvoConnectionSection } from "@ezenki/corvo-connection-react";
import "@ezenki/corvo-connection-react/styles.css";
import { settings } from "./corvo-settings";

export function CatalogConnections({ wire }: { wire: Wire }) {
  const [connectionIds, setConnectionIds] = useState<readonly string[]>([]);
  return (
    <CorvoConnectionSection
      wire={wire}
      settings={settings}
      connectionIds={connectionIds}
      onConnectionIdsChange={setConnectionIds}
    />
  );
}
```

### Vue

```vue
<script setup lang="ts">
import { ref } from "vue";
import type { Wire } from "@ezenki/deploy-commander-installer-interface";
import { CorvoConnectionSection } from "@ezenki/corvo-connection-vue";
import "@ezenki/corvo-connection-vue/styles.css";
import { settings } from "./corvo-settings";

const props = defineProps<{ wire: Wire }>();
const connectionIds = ref<readonly string[]>([]);
</script>

<template>
  <CorvoConnectionSection
    :wire="props.wire"
    :settings="settings"
    v-model:connection-ids="connectionIds"
  />
</template>
```

### Svelte

```svelte
<script lang="ts">
  import type { Wire } from '@ezenki/deploy-commander-installer-interface'
  import { CorvoConnectionSection } from '@ezenki/corvo-connection-svelte'
  import '@ezenki/corvo-connection-svelte/styles.css'
  import { settings } from './corvo-settings'

  let { wire }: { wire: Wire } = $props()
  let connectionIds = $state<readonly string[]>([])
</script>

<CorvoConnectionSection
  {wire}
  {settings}
  {connectionIds}
  onConnectionIdsChange={(ids) => (connectionIds = ids)}
/>
```

### Angular

Add `@import '@ezenki/corvo-connection-angular/styles.css';` to your global
stylesheet. Import the standalone component in the parent that renders it.

```ts
import { Component, Input } from "@angular/core";
import type { Wire } from "@ezenki/deploy-commander-installer-interface";
import { CorvoConnectionSection } from "@ezenki/corvo-connection-angular";
import { settings } from "./corvo-settings";

@Component({
  selector: "catalog-connections",
  standalone: true,
  imports: [CorvoConnectionSection],
  template: `
    <corvo-connection-section
      [wire]="wire"
      [settings]="settings"
      [connectionIds]="connectionIds"
      (connectionIdsChange)="connectionIds = $event"
    />
  `,
})
export class CatalogConnections {
  @Input({ required: true }) wire!: Wire;
  readonly settings = settings;
  connectionIds: readonly string[] = [];
}
```

## 4. Pass the selected connection to your runner

Persist the selected connection IDs in your manager’s configuration when the
selection needs to survive a reload. The change event carries IDs. Before
starting a run, read the selected connection again through the Manager SDK's
`getConnection` action. Verify that it still belongs to your manager and the
expected Corvo resource. If you allowed resource discovery, get the resource ID
from the authorized connection record and verify that it still identifies an
accessible internal Corvo resource. Use both verified IDs in the runner
reference. [Runner connection resolution](DEPLOYMENT_RUNNER_IMPLEMENTATION_GUIDE.md#consuming-resource-connections)

```ts
const reference = {
  type: "Connection",
  data: { resource: verifiedResource.id, connection: verifiedConnection.id },
} as const;
```
