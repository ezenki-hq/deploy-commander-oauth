# Create a connection block

Use `CreateConnectionSection` in the manager that **owns the resource**. Use `ConnectionSection` in a separate consuming manager to find an accessible resource, request a connection from its owner, and select the resulting connection. If you are setting up the manager interface or importing the stylesheet for the first time, start with [Use the Manager SDK](MANAGER_SDK_USAGE.md).

## 1. Define what the owner will share

Create a typed provider definition with `initialSettings` for editable fields and `onCreateConnection` to validate the draft and return the connection settings. Both callbacks receive a context with `resource` (the owned summary and private configuration), `callingManagerId` (from Deploy Commander), and `existingConnections` (for this resource and caller). `onCreateConnection` returns `{ metadata, external?, labels? }`. The SDK defaults `external` to `false`.

This example assumes the owner publishes a resource of type `http-service` with a `url` in its resource metadata. It asks the operator for a description and shares just the endpoint and description with the consumer.

```ts
import type { ResourceProviderInterfaces } from "@ezenki/deploy-commander-manager-sdk-core";

type ConnectionDraft = { description: string };

function parseEndpoint(value: unknown): string {
  if (typeof value === "string" && URL.canParse(value)) {
    const endpoint = new URL(value);
    if (
      ["http:", "https:"].includes(endpoint.protocol) &&
      !endpoint.username &&
      !endpoint.password
    )
      return endpoint.href;
  }
  throw new Error(
    "The HTTP service resource needs a valid endpoint URL without credentials.",
  );
}

export const providerInterfaces = {
  createConnection: {
    initialSettings: () => ({ description: "" }),
    onCreateConnection: (draft, context) => {
      if (context.resource.resource.type !== "http-service")
        throw new Error("Select an HTTP service resource.");

      const resourceMetadata = context.resource.config.metadata;
      const url = parseEndpoint(
        resourceMetadata &&
          typeof resourceMetadata === "object" &&
          "url" in resourceMetadata
          ? resourceMetadata.url
          : undefined,
      );

      const description = draft.description.trim();
      if (!description) throw new Error("Enter a connection description.");

      return { metadata: { url, description } };
    },
  },
} satisfies ResourceProviderInterfaces<ConnectionDraft>;
```

Save this as `connection-provider.ts`. Replace the resource type, URL rules, and metadata fields with your resource’s contract. The reference provider uses empty settings when the user only needs to confirm sharing. For deletion, supply `onDeleteConnection` only if your manager supports it. The provider scopes deletions to the connection rows for that caller and resource. See the [reference provider](examples/managers/dumb-cache/src/connection-provider.ts).

## 2. Render the block in the owner’s called view

The consumer opens the resource owner’s interface with metadata shaped like `{ purpose: "createConnection", resourceId }`. Use `isCreateConnectionInterfaceMetadata` to recognize that envelope. If you use `ManagerInvocationSection`, render your normal page in `standalone` and mount the provider only for a valid connection request in `called`.

```tsx
import type { ReactNode } from "react";
import type { Wire } from "@ezenki/deploy-commander-installer-interface";
import { isCreateConnectionInterfaceMetadata } from "@ezenki/deploy-commander-manager-sdk-core";
import {
  CreateConnectionSection,
  ManagerInvocationSection,
} from "@ezenki/deploy-commander-manager-sdk-react";
import "@ezenki/deploy-commander-manager-sdk-react/styles.css";
import { providerInterfaces } from "./connection-provider.js";

export function OwnerManager({ wire, home }: { wire: Wire; home: ReactNode }) {
  return (
    <ManagerInvocationSection
      wire={wire}
      definition={{ parseMetadata: (value) => value }}
      standalone={() => home}
      called={({ metadata, fail }) => {
        if (!isCreateConnectionInterfaceMetadata(metadata)) {
          return (
            <div>
              <p role="alert">
                This manager received an invalid connection request.
              </p>
              <button
                type="button"
                onClick={() => fail({ message: "Invalid connection request" })}
              >
                Return failure
              </button>
            </div>
          );
        }

        return (
          <CreateConnectionSection
            wire={wire}
            title="Connect to the HTTP service"
            {...providerInterfaces.createConnection}
          >
            {({ data, setData }) => (
              <label className="dcmsdk-field">
                <span className="dcmsdk-label">Description</span>
                <input
                  className="dcmsdk-input"
                  value={data.description}
                  onChange={(event) =>
                    setData({ description: event.currentTarget.value })
                  }
                />
              </label>
            )}
          </CreateConnectionSection>
        );
      }}
    />
  );
}
```

The example validates in `called` so it can offer an explicit failure action before mounting a provider. Once the provider is mounted, it owns the connection operation and its terminal response. The SDK loads and checks the owned resource and scoped connections, calls `onCreateConnection` when the user chooses **Create Connection**, submits the RPC, and returns `{ kind: "created", resourceId, connectionId }`. **Cancel** returns `{ kind: "cancelled" }`. There is no need to call `wire.close()`, `complete()`, or `fail()` from the provider handler.

React spreads the provider definition and uses a render function. Vue uses `:definition` and a slot. Svelte uses `definition` and a snippet. Angular uses `[definition]` and `CreateConnectionSectionBody` for its template. See [Connection sections and manager invocation](README.md#connection-sections-and-manager-invocation) for adapter examples.

## 3. Add a picker in the consuming manager

```tsx
import type { Wire } from "@ezenki/deploy-commander-installer-interface";
import { ConnectionSection } from "@ezenki/deploy-commander-manager-sdk-react";

export function ServicePicker({
  wire,
  connectionIds,
  setConnectionIds,
}: {
  wire: Wire;
  connectionIds: readonly string[];
  setConnectionIds(ids: readonly string[]): void;
}) {
  return (
    <ConnectionSection
      wire={wire}
      resource={{ filters: { type: "http-service" } }}
      data={{ connectionIds }}
      onDataChange={({ connectionIds: next }) => setConnectionIds(next)}
      autoSelectSingleConnection
    />
  );
}
```

Here `connectionIds` and `setConnectionIds` come from the consuming manager’s state, and `wire` belongs to that consumer. The picker uses public resource summaries and authorized connections. After a successful create, it checks the returned ID against the refreshed authorized connection list before selecting it. The picker defaults to one selection. `autoSelectSingleConnection` is optional and only selects a sole authorized connection when the selection is empty. **Remove** clears the selection and honors that choice for the resource while the picker remains mounted. The user can select it again manually.

If the selection is used for a deployment, validate it when the install action runs. The reference consumer reads the connection detail, validates the linked resource and application metadata, and passes the resource and connection IDs to the runner. See [the reference preflight](examples/managers/dumb-cache-setter/src/deployment.ts).

## Best practices from the implementation

- **Use the documented request shape and the owner’s wire.** The original published provider missed the request because it expected a different envelope. Dispatch on `purpose: "createConnection"` and `resourceId`. Derive the caller from Deploy Commander’s trusted context. Keep the consumer on public summaries and its own authorized connection reads.
- **Give one component responsibility for closing the request.** The invocation wrapper chooses the view. When the block is mounted, the provider handles the create or cancel result. Test that the normal path closes exactly once and that the consumer verifies the returned ID before selecting it. Keep selection separate from deletion and allow distinct connections for the same resource and caller.
- **Keep application metadata flat at write time.** Return `metadata: { url, description }` from the provider. The SDK sends the inner `{ url, description }` as the RPC `config` value, which becomes `config.metadata` on a connection detail read. An earlier extra wrapper put the URL at `config.metadata.metadata.url` and blocked installs. If you have older records, support that exact legacy shape on read and treat an explicitly present flat value as authoritative, even when invalid.
- **Report the specific preflight failure.** Distinguish a mismatched ID, ownership problem, inaccessible resource, unsupported resource type, and missing or invalid application metadata. Preserve useful RPC errors without dumping private configuration into the UI. For the reference internal connection, pass the resource and connection IDs to the runner and let it resolve the live network. `config.platform_connection` is optional in the interface response.
- **Test the round trip and removal.** Record the exact create payload and model the stored connection detail. Cover cancellation, scoped authorization, multiple connections, stale reads, and removal after automatic selection. Check that a rejected preflight issues no start request. Verify the embedded owner and consumer together in Deploy Commander before treating a recording-wire result as live confirmation.
