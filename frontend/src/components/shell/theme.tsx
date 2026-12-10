import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Monitor, Moon, Sun } from "lucide-react";
import { cn } from "cn";
import { DropdownMenu as DropdownMenuPrimitive } from "radix-ui";
import { useEffect } from "react";
import { toast } from "sonner";
import { toggleVariants } from "@/components/ui/toggle";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import {
  type AppSettings,
  appSettingsQuery,
  errorMessage,
  saveAppSettingsMutation,
  settingsKeys,
  store,
} from "@/lib/api";
import { applyTheme } from "@/lib/theme";

export const themes = [
  { value: store.Theme.ThemeSystem, label: "System", icon: Monitor },
  { value: store.Theme.ThemeLight, label: "Light", icon: Sun },
  { value: store.Theme.ThemeDark, label: "Dark", icon: Moon },
] as const;

/**
 * Applies the stored theme to the page whenever it changes. Until the
 * settings load, the page follows the system.
 */
export function useStoredTheme(): void {
  const { data } = useQuery(appSettingsQuery);
  const theme = data?.theme || store.Theme.ThemeSystem;
  useEffect(() => applyTheme(theme), [theme]);
}

/**
 * Saves a theme in the app settings. The page switches at once; a failed save
 * puts the stored theme back and says why.
 */
export function useSetTheme(): { theme: store.Theme; setTheme: (theme: store.Theme) => void } {
  const client = useQueryClient();
  const settings = useQuery(appSettingsQuery);
  const save = useMutation({
    ...saveAppSettingsMutation,
    onMutate: async (next: AppSettings) => {
      await client.cancelQueries({ queryKey: settingsKeys.app });
      const previous = client.getQueryData<AppSettings>(settingsKeys.app);
      client.setQueryData(settingsKeys.app, next);
      return { previous };
    },
    onError: (error, _next, context) => {
      if (context?.previous) client.setQueryData(settingsKeys.app, context.previous);
      toast.error("The theme could not be saved", { description: errorMessage(error) });
    },
  });
  return {
    theme: settings.data?.theme || store.Theme.ThemeSystem,
    setTheme: (theme) => {
      if (!settings.data || settings.data.theme === theme) return;
      save.mutate({ ...settings.data, theme });
    },
  };
}

/**
 * The same toggle group, built from menu radio items so it works inside a
 * dropdown: the menu's arrow keys reach each theme, and picking one keeps the
 * menu open. A plain ToggleGroup there is skipped by the keyboard, because
 * Radix menus only move focus between menu items.
 */
export function ThemeMenuToggle() {
  const { theme, setTheme } = useSetTheme();
  return (
    <DropdownMenuPrimitive.RadioGroup
      value={theme}
      onValueChange={(value) => setTheme(value as store.Theme)}
      aria-label="Theme"
      className="flex px-1.5 py-1"
    >
      {themes.map(({ value, label, icon: Icon }) => (
        <DropdownMenuPrimitive.RadioItem
          key={value}
          value={value}
          aria-label={label}
          title={label}
          onSelect={(event) => event.preventDefault()}
          className={cn(
            toggleVariants({ variant: "outline", size: "sm" }),
            "flex-1 rounded-none border-l-0 text-muted-foreground first:rounded-l-lg first:border-l last:rounded-r-lg",
            "data-highlighted:z-10 data-highlighted:border-ring data-highlighted:ring-[3px] data-highlighted:ring-ring/50",
            "data-[state=checked]:bg-foreground/15 data-[state=checked]:text-foreground",
          )}
        >
          <Icon aria-hidden />
        </DropdownMenuPrimitive.RadioItem>
      ))}
    </DropdownMenuPrimitive.RadioGroup>
  );
}

/**
 * System, Light and Dark as icons with accessible labels and tooltips, for
 * the settings page.
 */
export function ThemeToggle({ className }: { className?: string }) {
  const { theme, setTheme } = useSetTheme();
  return (
    <ToggleGroup
      type="single"
      variant="outline"
      size="sm"
      spacing={0}
      value={theme}
      onValueChange={(value) => {
        // Radix sends "" when the active item is clicked again; keep it.
        if (value) setTheme(value as store.Theme);
      }}
      aria-label="Theme"
      className={className}
    >
      {/* A native tooltip (title): a Radix tooltip trigger would take over the
          item's data-state, which marks the chosen theme. */}
      {themes.map(({ value, label, icon: Icon }) => (
        <ToggleGroupItem
          key={value}
          value={value}
          aria-label={label}
          title={label}
          className="flex-1 text-muted-foreground data-[state=on]:border-input data-[state=on]:bg-foreground/15 data-[state=on]:text-foreground data-[state=on]:hover:bg-foreground/15"
        >
          <Icon aria-hidden />
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  );
}
