import { useMutation, useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { Download, Eraser, Upload } from "lucide-react";
import { toast } from "sonner";
import { AccountsSection } from "@/components/settings/accounts-section";
import { ReviewSection } from "@/components/settings/review-section";
import { ThemeToggle } from "@/components/shell/theme";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import {
  autostartQuery,
  clearCacheMutation,
  errorMessage,
  exportSettingsMutation,
  importSettingsMutation,
  setAutostartMutation,
  storageInfoQuery,
} from "@/lib/api";

export const Route = createFileRoute("/settings")({
  component: SettingsPage,
});

/**
 * The settings: the theme, the start at login, how dashboards count and refresh (reading pace,
 * refresh interval, app-wide ignore globs), the accounts Greenlight found,
 * and where the settings live with their backup and the cache.
 */
function SettingsPage() {
  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-4 sm:gap-6">
      <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">Settings</h1>
      <Card>
        <CardHeader>
          <CardTitle>Appearance</CardTitle>
          <CardDescription>System follows the light or dark setting of your operating system.</CardDescription>
        </CardHeader>
        <CardContent>
          <ThemeToggle />
        </CardContent>
      </Card>
      <StartupCard />
      <ReviewSection />
      <AccountsSection />
      <DataCard />
    </div>
  );
}

/** The start at login; left out where the platform has none. */
function StartupCard() {
  const autostart = useQuery(autostartQuery);
  const setAutostart = useMutation(setAutostartMutation);
  if (autostart.isPending || autostart.data?.supported === false) return null;
  return (
    <Card className="@container">
      <CardHeader>
        <CardTitle>Startup</CardTitle>
      </CardHeader>
      <CardContent>
        {autostart.isError ? (
          <p role="alert" className="text-sm text-danger">
            Whether Greenlight starts at login could not be read: {errorMessage(autostart.error)}
          </p>
        ) : (
          <SettingRow
            title={<Label htmlFor="autostart">Start Greenlight at login</Label>}
            description={
              autostart.data.disabledBySystem
                ? "Greenlight is turned off in Windows' startup settings. Turn it on there, under Settings, Apps, Startup."
                : autostart.data.startsHidden
                  ? "It starts in the tray, without opening its window."
                  : undefined
            }
          >
            <Switch
              id="autostart"
              checked={autostart.data.enabled}
              disabled={setAutostart.isPending || autostart.data.disabledBySystem}
              onCheckedChange={(on) =>
                setAutostart.mutate(on, {
                  onError: (e) => toast.error("The start at login could not be changed", { description: errorMessage(e) }),
                })
              }
            />
          </SettingRow>
        )}
      </CardContent>
    </Card>
  );
}

function DataCard() {
  const storage = useQuery(storageInfoQuery);
  const exportSettings = useMutation(exportSettingsMutation);
  const importSettings = useMutation(importSettingsMutation);
  const clearCache = useMutation(clearCacheMutation);

  return (
    <Card className="@container">
      <CardHeader>
        <CardTitle>Data</CardTitle>
        <CardDescription>
          Dashboards, repo settings and the cache of pull requests live in one database on this computer.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <div className="flex flex-col gap-1">
          <span className="text-sm font-medium">Database</span>
          {storage.isPending ? (
            <Skeleton className="h-5 w-2/3" />
          ) : storage.isError ? (
            <span role="alert" className="text-sm text-danger">
              {errorMessage(storage.error)}
            </span>
          ) : (
            <code className="text-sm break-all text-muted-foreground">{storage.data.databasePath}</code>
          )}
        </div>
        <Separator />
        <SettingRow
          title="Back up the settings"
          description="Writes dashboards, repo settings and app settings to a YAML file, or replaces them all with one."
        >
          <Button
            variant="outline"
            className="h-10"
            disabled={exportSettings.isPending}
            onClick={() =>
              exportSettings.mutate(undefined, {
                onSuccess: (r) => {
                  if (!r.cancelled) toast.success("Settings exported", { description: r.path });
                },
                onError: (e) => toast.error("The settings could not be exported", { description: errorMessage(e) }),
              })
            }
          >
            <Download aria-hidden />
            Export
          </Button>
          <Button
            variant="outline"
            className="h-10"
            disabled={importSettings.isPending}
            onClick={() =>
              importSettings.mutate(undefined, {
                onSuccess: (r) => {
                  if (!r.cancelled) toast.success("Settings imported", { description: r.path });
                },
                onError: (e) => toast.error("The settings could not be imported", { description: errorMessage(e) }),
              })
            }
          >
            <Upload aria-hidden />
            Import
          </Button>
        </SettingRow>
        <Separator />
        <SettingRow
          title="Clear the cache"
          description="Removes the stored responses and pull requests. The settings stay; the next refresh fetches everything again."
        >
          <Button
            variant="outline"
            className="h-10"
            disabled={clearCache.isPending}
            onClick={() =>
              clearCache.mutate(undefined, {
                onSuccess: () => toast.success("Cache cleared"),
                onError: (e) => toast.error("The cache could not be cleared", { description: errorMessage(e) }),
              })
            }
          >
            <Eraser aria-hidden />
            Clear cache
          </Button>
        </SettingRow>
      </CardContent>
    </Card>
  );
}

/** A setting with its explanation; the actions move below it in narrow cards. */
function SettingRow({ title, description, children }: { title: React.ReactNode; description?: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-3 @md:flex-row @md:items-center @md:justify-between @md:gap-6">
      <div className="flex min-w-0 flex-col gap-1">
        <span className="text-sm font-medium">{title}</span>
        {description ? <span className="text-sm text-muted-foreground">{description}</span> : null}
      </div>
      <div className="flex shrink-0 gap-2">{children}</div>
    </div>
  );
}
