import { useForm } from "@tanstack/react-form";
import { useMutation, useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { TriangleAlert } from "lucide-react";
import { toast } from "sonner";
import { z } from "zod";
import {
  CategoryEditor,
  categoriesFromDrafts,
  categoryDrafts,
  categoryDraftsSchema,
} from "@/components/settings/category-editor";
import { GlobField, globsFromText } from "@/components/settings/glob-field";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import {
  appSettingsQuery,
  dashboardsQuery,
  errorMessage,
  parseRepoKey,
  type RepoKey,
  type RepoSettings,
  repoKeyOf,
  repoSettingsQuery,
  saveRepoSettingsMutation,
} from "@/lib/api";

export const Route = createFileRoute("/repos/$repoKey/settings")({
  component: RepoSettingsPage,
});

/**
 * A repo's settings, which apply on every dashboard that pins it: its own
 * ignore globs, added to the app-wide ones, and "Required approvals". The
 * repo key looks like "github:github.com/owner/name"; the router encodes and
 * decodes it.
 */
function RepoSettingsPage() {
  const { repoKey } = Route.useParams();
  const key = parseRepoKey(repoKey);
  const settings = useQuery({ ...repoSettingsQuery(key ?? { providerKind: "", serverHost: "", repoFullPath: "" }), enabled: key !== null });

  if (!key) return <p className="text-muted-foreground">This page does not exist.</p>;
  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-4 sm:gap-6">
      <div className="flex min-w-0 flex-col gap-1">
        <h1 className="truncate text-xl font-semibold tracking-tight sm:text-2xl">{key.repoFullPath}</h1>
        <p className="text-sm text-muted-foreground">
          Repo settings on {key.serverHost}. They apply on every dashboard that pins this repo.
        </p>
      </div>
      {settings.isPending ? (
        <Skeleton className="h-64 rounded-xl" />
      ) : settings.isError ? (
        <div role="alert" className="flex items-start gap-2 text-sm text-danger">
          <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          <span>The repo settings could not be loaded: {errorMessage(settings.error)}</span>
        </div>
      ) : (
        <RepoSettingsForm key={repoKey} repo={key} initial={settings.data} />
      )}
    </div>
  );
}

const repoSettingsSchema = z
  .object({
    globs: z.string(),
    categories: categoryDraftsSchema,
    followForge: z.boolean(),
    required: z.number(),
  })
  .refine((v) => v.followForge || (Number.isInteger(v.required) && v.required >= 0), {
    message: "Enter a whole number of approvals, 0 or more.",
    path: ["required"],
  });

function RepoSettingsForm({ repo, initial }: { repo: RepoKey; initial: RepoSettings }) {
  const save = useMutation(saveRepoSettingsMutation);
  const app = useQuery(appSettingsQuery);
  const dashboards = useQuery(dashboardsQuery);
  // A dashboard's categories come before the app's, as Go resolves them.
  const broader = [
    ...(dashboards.data ?? []).filter((d) => d.repos.some((r) => repoKeyOf(r) === repoKeyOf(repo))).flatMap((d) => d.categories),
    ...(app.data?.categories ?? []),
  ];
  const form = useForm({
    defaultValues: {
      globs: initial.ignoreGlobs.join("\n"),
      categories: categoryDrafts(initial.categories),
      followForge: initial.requiredApprovals === null,
      required: initial.requiredApprovals ?? 1,
    },
    validators: { onSubmit: repoSettingsSchema },
    onSubmit: async ({ value, formApi }) => {
      try {
        const saved = await save.mutateAsync({
          ...repo,
          ignoreGlobs: globsFromText(value.globs),
          requiredApprovals: value.followForge ? null : value.required,
          categories: categoriesFromDrafts(value.categories),
        });
        formApi.reset({
          globs: saved.ignoreGlobs.join("\n"),
          categories: categoryDrafts(saved.categories),
          followForge: saved.requiredApprovals === null,
          required: saved.requiredApprovals ?? value.required,
        });
        toast.success("Repo settings saved");
      } catch (error) {
        toast.error("The repo settings could not be saved", { description: errorMessage(error) });
      }
    },
  });

  return (
    <form
      className="flex flex-col gap-4 sm:gap-6"
      onSubmit={(e) => {
        e.preventDefault();
        void form.handleSubmit();
      }}
    >
      <Card>
        <CardHeader>
          <CardTitle>Ignored files</CardTitle>
          <CardDescription>
            Added to the app-wide ignore globs from the settings and to the files the repo's .gitattributes marks as
            generated.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form.Field name="globs">
            {(field) => (
              <GlobField
                id="repo-globs"
                label="Ignore globs of this repo"
                value={field.state.value}
                onChange={field.handleChange}
                onBlur={field.handleBlur}
              />
            )}
          </form.Field>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>File categories</CardTitle>
          <CardDescription>
            Added to the app-wide categories and to those of each dashboard that pins this repo. A file that several
            categories match counts in this repo's.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form.Field name="categories">
            {(field) => (
              <CategoryEditor
                label="File categories of this repo"
                description="Use the name of an existing category to add globs to it, or a new name for a category of its own."
                broader={broader}
                value={field.state.value}
                onChange={field.handleChange}
                onBlur={field.handleBlur}
                error={field.state.meta.errors.map((e) => e?.message).join(" ") || undefined}
              />
            )}
          </form.Field>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>Required approvals</CardTitle>
          <CardDescription>
            How many approvals a pull request needs before it counts as ready to merge. A reviewer who requested
            changes always blocks it.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <form.Field name="followForge">
            {(field) => (
              <div className="flex items-center justify-between gap-4">
                <div className="flex flex-col gap-1">
                  <Label htmlFor="follow-forge">Follow the forge</Label>
                  <span className="text-sm text-muted-foreground">
                    Use the branch protection or approval rules the forge reports.
                  </span>
                </div>
                <Switch id="follow-forge" checked={field.state.value} onCheckedChange={field.handleChange} />
              </div>
            )}
          </form.Field>
          <form.Subscribe selector={(s) => s.values.followForge}>
            {(follow) =>
              follow ? null : (
                <form.Field name="required">
                  {(field) => (
                    <div className="flex flex-col gap-2">
                      <Label htmlFor="required-approvals">Approvals needed</Label>
                      <Input
                        id="required-approvals"
                        type="number"
                        inputMode="numeric"
                        min={0}
                        step={1}
                        className="h-10 w-32"
                        value={Number.isNaN(field.state.value) ? "" : field.state.value}
                        onChange={(e) => field.handleChange(e.target.valueAsNumber)}
                        onBlur={field.handleBlur}
                        aria-invalid={field.state.meta.errors.length > 0}
                      />
                      {field.state.meta.errors.length > 0 ? (
                        <p className="text-sm text-danger">{field.state.meta.errors.map((e) => e?.message).join(" ")}</p>
                      ) : null}
                    </div>
                  )}
                </form.Field>
              )
            }
          </form.Subscribe>
        </CardContent>
      </Card>
      <form.Subscribe selector={(s) => [s.isSubmitting, s.isDirty] as const}>
        {([submitting, dirty]) => (
          <div className="flex justify-end">
            <Button type="submit" className="h-10" disabled={submitting || !dirty}>
              Save
            </Button>
          </div>
        )}
      </form.Subscribe>
    </form>
  );
}
