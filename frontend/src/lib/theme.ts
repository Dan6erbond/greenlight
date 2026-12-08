/**
 * Light and dark mode follow the operating system. shadcn/ui's dark styles
 * hang off a `dark` class on <html>, so mirror the media query onto it.
 */
export function followSystemTheme(): () => void {
  const media = window.matchMedia("(prefers-color-scheme: dark)");
  const apply = () => document.documentElement.classList.toggle("dark", media.matches);
  apply();
  media.addEventListener("change", apply);
  return () => media.removeEventListener("change", apply);
}
