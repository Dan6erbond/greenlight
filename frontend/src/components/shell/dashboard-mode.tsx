import { GitPullRequestArrow, ScanEye } from "lucide-react";
import { domain } from "@/lib/api";

/** The two dashboard modes with their names and icons. */
export const dashboardModes = [
  {
    value: domain.DashboardMode.ModeReviewing,
    label: "Reviewing",
    description: "Other people's pull requests, with how much is left to review.",
    icon: ScanEye,
  },
  {
    value: domain.DashboardMode.ModeMyPRs,
    label: "My PRs",
    description: "Your own pull requests, with how close each is to merging.",
    icon: GitPullRequestArrow,
  },
] as const;

export function modeInfo(mode: string) {
  return dashboardModes.find((m) => m.value === mode) ?? dashboardModes[0];
}
