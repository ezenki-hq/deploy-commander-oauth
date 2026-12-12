# Use the Deploy Commander Manager SDK

Use the SDK to build a manager interface that opens inside Deploy Commander. The core package provides typed actions for resources, connections, runs, and Commander extensions. The UI packages provide configuration sections, connection pickers, run actions, and status and event displays. For the owner side of a connection request, see [Create a connection block](CREATE_CONNECTION_BLOCK.md).

Extension actions use the published installer interface's stable `Wire` and
expose `getExtensions`, `getExtension`, and `callExtension`:

```ts
import { createExtensionActions } from "@ezenki/deploy-commander-manager-sdk-core";

const extensions = createExtensionActions(wire);
const discovered = await extensions.getExtensions({ kind: "cache", limit: 25 });
const response = await extensions.callExtension(discovered.items[0].manager_id, {
  operation: "refresh",
});
```

The response body is base64 encoded; use `status` and `content_type` before
decoding it. See the [manager interface guide](docs/integrations/MANAGER_INTERFACE_GUIDE.md#discover-and-call-commander-extensions)
for caller identity, signature verification, and replay protection requirements.

## 1. Install the packages and set up the wire

For a React manager, install the SDK and installer interface in your application. For Vue, Svelte, or Angular, replace `-react` with the adapter for your framework. See the [README](README.md#packages) for supported framework versions.

```sh
npm install @ezenki/deploy-commander-manager-sdk-core @ezenki/deploy-commander-manager-sdk-react @ezenki/deploy-commander-installer-interface
```

At the manager entry point, create a `Wire` with `createWire` from `@ezenki/deploy-commander-installer-interface` when the UI opens inside Deploy Commander. Keep it for the lifetime of that interface and call `wire.end()` during cleanup. For a direct browser visit, show a message explaining where to open the manager. The [reference entry point](examples/managers/shared/ManagerInterfaceRoot.tsx) shows wire setup, cleanup, and event forwarding. Use `createCoreActions(wire)` for typed calls that depend on the current manager.

## 2. Import the packaged styles and render a section

Import the adapter’s `styles.css` once at your application entry point. The generated stylesheet includes the SDK utilities. Your manager can use it without a Tailwind build or a source scan of the SDK.

The `dcmsdk-installer-shell` wrapper opts into the dark installer layout. Pair it with `dcmsdk-installer-content` for the centered column. Use regular SDK classes on fields and actions inside the layout. The wrapper is optional when using standard light or dark SDK styles.

```tsx
import type { Wire } from "@ezenki/deploy-commander-installer-interface";
import {
  createCoreActions,
  type StartRunConfig,
} from "@ezenki/deploy-commander-manager-sdk-core";
import { ConfigurationSection } from "@ezenki/deploy-commander-manager-sdk-react";
import "@ezenki/deploy-commander-manager-sdk-react/styles.css";

type Settings = { port: number };

export function Installer({
  wire,
  buildSetup,
}: {
  wire: Wire;
  buildSetup(settings: Readonly<Settings>): StartRunConfig;
}) {
  const actions = createCoreActions(wire);

  return (
    <main className="dcmsdk-installer-shell">
      <div className="dcmsdk-installer-content">
        <h1 className="dcmsdk-installer-title">Install the service</h1>
        <ConfigurationSection<Settings>
          title="Service settings"
          initialData={{ port: 8081 }}
          actions={{
            install: {
              label: "Install",
              execute: async ({ data }) => {
                if (
                  !Number.isInteger(data.port) ||
                  data.port < 1 ||
                  data.port > 65535
                )
                  throw new Error("Enter a port between 1 and 65535.");
                await actions.startRun(buildSetup(data));
              },
            },
          }}
        >
          {({ data, setData, loading, readOnly }) => (
            <label className="dcmsdk-field">
              <span className="dcmsdk-label">Local port</span>
              <input
                className="dcmsdk-input"
                type="number"
                min={1}
                max={65535}
                value={Number.isNaN(data.port) ? "" : data.port}
                disabled={loading || readOnly}
                onChange={(event) =>
                  setData({ port: event.currentTarget.valueAsNumber })
                }
              />
            </label>
          )}
        </ConfigurationSection>
      </div>
    </main>
  );
}
```

`buildSetup` is your manager’s function for preparing the runner payload. See [the reference setup payload](examples/managers/dumb-cache/src/deployment.ts) and the [runner implementation guide](docs/integrations/DEPLOYMENT_RUNNER_IMPLEMENTATION_GUIDE.md). Use `initialData` for local state or `data` and `onDataChange` together for state owned by the parent. Field edits update the form. The action receives the current values when clicked. See [Configuration sections](README.md#configuration-sections) for the Vue, Svelte, and Angular equivalents.

Use `dcmsdk-installer-fields` for fields that should stack on small screens and form two columns from 640px. The installer also supplies classes for [a branded header, status pill, and completion card](examples/managers/shared/InstallerShell.tsx). You supply the labels, branding, and the state that controls when each element appears.

## 3. Drive actions and events from the right queue

If one button should change with deployment state, pass `runAction={{ lastRun, selectAction }}` to `ConfigurationSection`, or use the standalone `RunAction` with the same selector. The selector returns a `SectionAction` or `null`. Pass `null` as `lastRun` when a successful history read found no runs. While the first read is pending or has failed, keep that state separate and withhold the action.

For live messages, create one `createRunEventSource` per wire. The source needs an authoritative lookup such as `async (id) => (await RPC.SetupCheckedRPCCaller(wire).getRun(id)).run`. Forward events from the wire to `source.receive(event)`, and render `<LatestRunEvent source={source} />` for the default queue or add `queue="deploy"` for that exact named queue. It appears once a structured update arrives. Keep the latest run status for button selection and completion, since event display and run history serve different purposes. See the [reference run section](examples/managers/shared/RunDeploymentSection.tsx).

## 4. Build and open the manager

Build the interface with your framework’s production build. Use the installer interface CLI to publish those built assets through your manager manifest, then open the manager inside Deploy Commander. The [interface guide](docs/integrations/MANAGER_INTERFACE_GUIDE.md#publishing-a-built-manager-interface) covers publication, and the [reference manager README](examples/README.md) gives the repository’s workspace commands.

## Best practices from the implementation

- **Consume the public stylesheet.** The first pass loaded styling from an example directory, which left other managers without the theme. Import the package subpath and apply `dcmsdk-installer-shell` where the layout belongs. Verify a production consumer bundle and check the layout around 640px, keyboard focus, and any screens outside the wrapper.
- **Use explicit actions for mutations.** Loading, field edits, and event delivery should leave deployment state alone. Read the current form and connection values when Install is clicked. A teardown that uses no connection, such as the reference manager’s, should still work after a connection is removed.
- **Reconcile accepted runs before re-enabling actions.** A run can be accepted before it appears in history. Keep the action disabled during submission and while the accepted ID is being reconciled. Ignore stale responses, check the returned run ID and queue, and refresh history while work is active so missed terminal events do not leave the UI stuck. Keep the section body usable when the selector returns `null`.
- **Keep the default queue distinct from named queues.** Omit the `queue` prop on `LatestRunEvent` for the default. A queue named `main` is a different queue. A `run-start` can trigger a refresh, while structured updates supply text for the event display. Logs belong in a log view.
- **Verify the workflow that ships.** Run the build and format checks, then exercise the installed stylesheet and both embedded entry points. Recording-wire tests can verify payloads, stale reads, and action transitions. A live check covers deployment, event delivery, and runner behavior in the target instance. Keep publication separate from the local build and credentials out of committed files and browser bundles.
