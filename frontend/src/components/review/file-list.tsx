import { cn } from "cn";
import { Circle, CircleCheck, CircleDashed } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { core, type FileView } from "@/lib/api";
import { asCategoryColor, categoryBg } from "@/lib/category-colors";
import { formatCount, plural } from "./format";
import { MaybeLink } from "./pr-row";

/** The groups of the list, in order; a file is in the first that takes it. */
const groups: { title: string; takes: (f: FileView) => boolean }[] = [
  { title: "Ignored, not counted", takes: (f) => f.ignored },
  { title: "Viewed", takes: (f) => f.viewed },
  { title: "Counts as viewed", takes: (f) => f.considered !== core.ConsideredReason.$zero },
  { title: "Left to view", takes: () => true },
];

/**
 * Changed files, grouped by how they count: those left to view first, the
 * ignored ones last. `wholeFiles` are paths whose lines are the whole pull
 * request's.
 */
export function FileList({ files, wholeFiles = [] }: { files: FileView[]; wholeFiles?: string[] }) {
  const whole = new Set(wholeFiles);
  return (
    <div className="@container flex flex-col gap-5">
      {groups.toReversed().map((g) => {
        const own = files.filter((f) => groups.find((other) => other.takes(f)) === g);
        if (own.length === 0) return null;
        return (
          <section key={g.title} className="flex flex-col gap-1" aria-label={g.title}>
            <h3 className="text-xs font-medium text-muted-foreground">
              {g.title} ({formatCount(own.length)})
            </h3>
            <ul className="flex flex-col divide-y">
              {own.map((f) => (
                <FileRow key={f.path} file={f} whole={whole.has(f.path)} />
              ))}
            </ul>
          </section>
        );
      })}
    </div>
  );
}

function FileRow({ file: f, whole }: { file: FileView; whole: boolean }) {
  const reason = consideredText(f);
  const Icon = f.viewed ? CircleCheck : reason ? CircleDashed : Circle;
  const slash = f.path.lastIndexOf("/") + 1;
  return (
    // Long lists skip the layout of rows that are scrolled out of view.
    <li className="flex items-start gap-2 py-1.5 [contain-intrinsic-size:auto_2.25rem] [content-visibility:auto]">
      <Icon
        className={cn("mt-1 size-4 shrink-0", f.viewed ? "text-success" : "text-muted-foreground")}
        aria-label={f.viewed ? "Viewed" : reason ? "Counts as viewed" : "Not viewed"}
      />
      <div className="flex min-w-0 flex-1 flex-col gap-x-3 @md:flex-row @md:items-start @md:justify-between">
        <div className="flex min-w-0 flex-col">
          <MaybeLink url={f.url} className={cn("min-w-0 [overflow-wrap:anywhere]", f.deleted && "line-through")}>
            <span>
              <span className="text-muted-foreground">{f.path.slice(0, slash)}</span>
              {f.path.slice(slash)}
            </span>
          </MaybeLink>
          {reason ? <span className="text-xs text-muted-foreground">{reason}</span> : null}
          {whole ? (
            <span className="text-xs text-muted-foreground">Lines of the whole pull request; the forge left out what changed since.</span>
          ) : null}
        </div>
        <div className="flex min-h-6 shrink-0 items-center gap-2 text-xs">
          {f.category ? (
            <Badge variant="outline">
              <span className={cn("size-2 rounded-full", categoryBg[asCategoryColor(f.category.color)])} aria-hidden />
              {f.category.name}
            </Badge>
          ) : null}
          <span className="tabular-nums" aria-label={`${plural(f.additions, "line")} added, ${formatCount(f.deletions)} removed`}>
            <span className="text-success">+{formatCount(f.additions)}</span>{" "}
            <span className="text-danger">−{formatCount(f.deletions)}</span>
          </span>
        </div>
      </div>
    </li>
  );
}

/** Why a file that is not viewed counts as viewed; undefined when it does not. */
function consideredText(f: FileView): string | undefined {
  switch (f.considered) {
    case core.ConsideredReason.ConsideredIgnored:
      return "Matches an ignore glob or is marked as generated in .gitattributes";
    case core.ConsideredReason.ConsideredDeleted:
      return "Deleted, so there is nothing left to read";
    case core.ConsideredReason.ConsideredCategory:
      return `${f.category?.name ?? "Its category"} counts as progress`;
    default:
      return undefined;
  }
}
