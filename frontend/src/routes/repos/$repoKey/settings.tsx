import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { TriangleAlert } from "lucide-react";
import { toast } from "sonner";
import { z } from "zod";
import { useAppForm } from "@/components/form/app-form";
import { changedFields, useStoredDefaults } from "@/components/form/stored";
import { FileRulesFields, fileRulesOf, fileRulesSchema, fileRulesToSave } from "@/components/settings/file-rules";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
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
    files: fileRulesSchema,
    followForge: z.boolean(),
    required: z.number(),
  })
  .refine((v) => v.followForge || (Number.isInteger(v.required) && v.required >= 0), {
    message: "Enter a whole number of approvals, 0 or more.",
    path: ["required"],
  });

function valuesOf(s: RepoSettings) {
  return {
    files: fileRulesOf(s),
    followForge: s.requiredApprovals === null,
    required: s.requiredApprovals ?? 1,
  };
}

/** What the form saves of the repo's settings. */
function toSave(v: ReturnType<typeof valuesOf>) {
  return { requiredApprovals: v.followForge ? null : v.required, ...fileRulesToSave(v.files) };
}

function RepoSettingsForm({ repo, initial }: { repo: RepoKey; initial: RepoSettings }) {
  const client = useQueryClient();
  const save = useMutation(saveRepoSettingsMutation);
  const app = useQuery(appSettingsQuery);
  const dashboards = useQuery(dashboardsQuery);
  // A dashboard's categories come before the app's, as Go resolves them.
  const broader = [
    ...(dashboards.data ?? []).filter((d) => d.repos.some((r) => repoKeyOf(r) === repoKeyOf(repo))).flatMap((d) => d.categories),
    ...(app.data?.categories ?? []),
  ];
  const defaults = useStoredDefaults(valuesOf(initial));
  const form = useAppForm({
    defaultValues: defaults.values,
    validators: { onSubmit: repoSettingsSchema },
    onSubmit: async ({ value, formApi }) => {
      try {
        const latest = await client.fetchQuery({ ...repoSettingsQuery(repo), staleTime: 0 });
        const saved = await save.mutateAsync({ ...latest, ...changedFields(toSave(defaults.values), toSave(value)) });
        formApi.reset(valuesOf(saved));
        toast.success("Repo settings saved");
      } catch (error) {
        toast.error("The repo settings could not be saved", { description: errorMessage(error) });
      }
    },
  });
  defaults.follow(useSelector(form.store, (s) => s.isTouched));

  return (
    <form.AppForm>
      <form.Form className="flex flex-col gap-4 sm:gap-6">
        <FileRulesFields
          form={form}
          fields="files"
          scope="of this repo"
          categoriesDescription="Use the name of an existing category to add globs to it, or a new name for a category of its own."
          broader={broader}
          layout={(globs, categories) => (
            <>
              <Card>
                <CardHeader>
                  <CardTitle>Ignored files</CardTitle>
                  <CardDescription>
                    Added to the app-wide ignore globs from the settings and to the files the repo's .gitattributes marks
                    as generated.
                  </CardDescription>
                </CardHeader>
                <CardContent>{globs}</CardContent>
              </Card>
              <Card>
                <CardHeader>
                  <CardTitle>File categories</CardTitle>
                  <CardDescription>
                    Added to the app-wide categories and to those of each dashboard that pins this repo. A file that
                    several categories match counts in this repo's.
                  </CardDescription>
                </CardHeader>
                <CardContent>{categories}</CardContent>
              </Card>
            </>
          )}
        />
        <Card>
          <CardHeader>
            <CardTitle>Required approvals</CardTitle>
            <CardDescription>
              How many approvals a pull request needs before it counts as ready to merge. A reviewer who requested
              changes always blocks it.
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <div className="flex items-center justify-between gap-4">
              <div className="flex flex-col gap-1">
                <Label htmlFor="follow-forge">Follow the forge</Label>
                <span className="text-sm text-muted-foreground">
                  Use the branch protection or approval rules the forge reports.
                </span>
              </div>
              <form.AppField name="followForge">{(field) => <field.SwitchField id="follow-forge" />}</form.AppField>
            </div>
            <form.Subscribe selector={(s) => s.values.followForge}>
              {(follow) =>
                follow ? null : (
                  <form.AppField name="required">
                    {(field) => <field.NumberField label="Approvals needed" min={0} />}
                  </form.AppField>
                )
              }
            </form.Subscribe>
          </CardContent>
        </Card>
        <div className="flex justify-end">
          <form.SubmitButton />
        </div>
      </form.Form>
    </form.AppForm>
  );
}
