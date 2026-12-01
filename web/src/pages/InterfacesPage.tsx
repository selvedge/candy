import { InterfacesPanel } from "@/components/InterfacesPanel";

/** Interfaces (spec 6.5): reachable from every page through the header nav. */
export function InterfacesPage() {
  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto flex w-full max-w-7xl flex-col gap-4 px-6 py-6">
        <div className="flex min-h-8 flex-wrap items-baseline gap-2">
          <h1 className="text-lg font-semibold">Interfaces</h1>
          <span className="text-xs text-slate-500">
            Every CAN adapter seen on this host, by pinned name. Adapters appear
            and disappear as they are plugged in and removed.
          </span>
        </div>
        <InterfacesPanel />
      </div>
    </div>
  );
}
