/**
 * shadcn/ui's dark styles hang off a `dark` class on <html>. The stored theme
 * decides it: "light" and "dark" force it, "system" (the default) mirrors the
 * operating system's setting and follows it while the app runs.
 */
const media = window.matchMedia("(prefers-color-scheme: dark)");
/** "system", "light" or "dark", the values of the stored theme (store.Theme). */
let current = "system";

function apply() {
  const dark = current === "dark" || (current === "system" && media.matches);
  document.documentElement.classList.toggle("dark", dark);
  document.documentElement.style.colorScheme = dark ? "dark" : "light";
}

media.addEventListener("change", apply);

/** Applies a theme to the page; call it whenever the stored theme changes. */
export function applyTheme(theme: string): void {
  current = theme;
  apply();
}

/** Marks the page with the platform, for platform-specific styles. */
export function applyPlatform(platform: string): void {
  document.documentElement.dataset.platform = platform;
}

/**
 * Marks the page translucent when the window really has a translucent
 * backdrop (Mica on Windows 11, the translucent backdrop on macOS; Go decides,
 * see ShellService.BackdropSupported). index.css then lets it show through
 * the sidebar and keeps the content on a layer above it. Older Windows
 * versions, Linux and a plain browser keep the opaque page.
 */
export function applyBackdrop(translucent: boolean): void {
  document.documentElement.classList.toggle("translucent", translucent);
}
