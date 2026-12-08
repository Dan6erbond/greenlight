import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/settings")({
  component: AppSettings,
});

/** Placeholder for the app settings; the real form comes in a later batch. */
function AppSettings() {
  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-2">
      <h1 className="text-2xl font-semibold tracking-tight">Settings</h1>
      <p className="text-sm text-muted-foreground">
        App settings (ignore globs, reading pace and refresh interval) come in a later step.
      </p>
    </div>
  );
}
