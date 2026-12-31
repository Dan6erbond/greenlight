import { QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { installWindowFocusListener, queryClient } from "@/lib/query";
import { backdropSupported, installUpdateListeners, onPlatformKnown, platform } from "@/lib/api";
import { applyBackdrop, applyPlatform, applyTheme } from "@/lib/theme";
import { installSyncStatusListener } from "@/stores/sync-status";
import { router } from "./router";
import "./index.css";

// Follow the system until the stored theme has loaded (useStoredTheme).
applyTheme("system");
applyPlatform(platform());
onPlatformKnown(() => applyPlatform(platform()));
void backdropSupported().then(applyBackdrop);
installWindowFocusListener();
installSyncStatusListener();
installUpdateListeners(queryClient);

const container = document.getElementById("root");
if (!container) throw new Error("The #root element is missing from index.html");

createRoot(container).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
);
