import { NavLink } from "react-router-dom";
import { OctagonX, Users, WifiOff } from "lucide-react";
import { api } from "@/lib/api";
import { cn } from "@/lib/utils";
import { runAction, useApp } from "@/store/app";
import { Logo } from "./Logo";
import { Button } from "./ui/button";
import { Tip } from "./ui/tooltip";

const NAV = [
  { to: "/equipment", label: "Equipment" },
  { to: "/scenarios", label: "Scenarios" },
  { to: "/run", label: "Run" },
  { to: "/interfaces", label: "Interfaces" },
];

export function Header() {
  const run = useApp((s) => s.run);
  const connected = useApp((s) => s.connected);
  const clients = useApp((s) => s.clients);
  const faults = useApp(
    (s) => s.interfaces.filter((i) => i.fault || i.state === "bus-off").length,
  );

  return (
    <header className="shrink-0 border-b border-slate-200 bg-white">
      <div className="mx-auto flex h-12 w-full max-w-7xl items-center gap-4 px-6">
        <NavLink to="/" className="flex items-center gap-2">
          <Logo />
          <span className="text-lg font-bold tracking-tight" aria-label="CANdy">
            <span className="text-candy-500">CAN</span>dy
          </span>
        </NavLink>

        <nav className="flex h-full items-stretch gap-1">
          {NAV.map((n) => (
            <NavLink
              key={n.to}
              to={n.to}
              className={({ isActive }) =>
                cn(
                  "flex items-center border-b-2 px-3 font-medium",
                  isActive
                    ? "border-candy-500 text-slate-900"
                    : "border-transparent text-slate-500 hover:text-slate-900",
                )
              }
            >
              {n.label}
              {n.to === "/interfaces" && faults > 0 && (
                <Tip
                  text={`${faults} interface${faults === 1 ? "" : "s"} with a fault`}
                >
                  <span className="ml-1.5 size-2 rounded-full bg-red-500" />
                </Tip>
              )}
            </NavLink>
          ))}
        </nav>

        <div className="flex min-w-0 flex-1 items-center justify-end gap-3">
          {!connected && (
            <span
              className="flex items-center gap-1.5 rounded bg-red-600 px-2 py-1 text-xs font-semibold text-white"
              role="status"
            >
              <WifiOff className="size-3.5" />
              Disconnected, retrying
            </span>
          )}

          <div
            className={cn(
              "flex min-w-0 items-center gap-2",
              !connected && "opacity-50",
            )}
          >
            <span
              className={cn(
                "flex shrink-0 items-center gap-1.5 rounded px-2 py-1 text-xs font-semibold",
                run.active
                  ? "bg-emerald-100 text-emerald-800"
                  : "bg-slate-100 text-slate-600",
              )}
            >
              <span
                className={cn(
                  "size-2 rounded-full",
                  run.active ? "animate-pulse bg-emerald-500" : "bg-slate-400",
                )}
              />
              {run.active ? "Running" : "Idle"}
            </span>
            {run.active && (
              <NavLink
                to="/run"
                className="truncate font-medium hover:underline"
                title="Active scenario"
              >
                {run.scenario_name || run.scenario_id}
              </NavLink>
            )}
          </div>

          <Tip text={`${clients} browser${clients === 1 ? "" : "s"} connected`}>
            <span className="flex shrink-0 items-center gap-1 text-slate-600">
              <Users className="size-4" />
              <span className="font-mono">{clients}</span>
            </span>
          </Tip>

          {run.active && (
            <Button
              variant="destructive"
              size="default"
              className="font-bold"
              onClick={() => void runAction(api.stopRun())}
            >
              <OctagonX />
              Stop all
            </Button>
          )}
        </div>
      </div>
    </header>
  );
}
