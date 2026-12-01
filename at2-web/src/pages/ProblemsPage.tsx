import {
  createSortedRowModel,
  flexRender,
  rowSortingFeature,
  sortFns,
  tableFeatures,
  useTable,
  type ColumnDef,
  type SortingState,
} from "@tanstack/react-table";
import { formatDistanceToNowStrict } from "date-fns";
import { ArrowDown, ArrowUp, ChevronsUpDown } from "lucide-react";
import { useCallback, useEffect, useMemo, useState, type FC } from "react";
import { useTranslation } from "react-i18next";
import { useAuth } from "../AuthContext";
import { AuthGuard } from "../components/AuthGuard";
import { Alert, AlertDescription } from "../components/ui/alert";
import { Button } from "../components/ui/button";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "../components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../components/ui/table";
import { apiPath } from "../config";
import { useLocale } from "../locale";
import type { Problem, ProblemKind } from "../schema";

const POLL_INTERVAL_MS = 60_000;

// i18n keys (English source text) describing each problem kind.
const problemDescriptions: Record<ProblemKind, string> = {
  LostContactBatteryPoweredZigbeeDevice:
    "No data from battery-powered sensor, please replace the battery.",
  LostContactMainsPoweredZigbeeDevice: "No data from mains-powered device.",
  LostContactPowerMeter:
    'No data from the power meter. Please reset it with the "PM Lewy" and "PM Prawy" circuit breakers.',
};

export const ProblemsPage: FC = () => (
  <AuthGuard>
    <ProblemsList />
  </AuthGuard>
);

const ProblemsList: FC = () => {
  const { t } = useTranslation();
  const { invalidateSession } = useAuth();

  const [problems, setProblems] = useState<Problem[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  const fetchProblems = useCallback(
    async (signal?: AbortSignal) => {
      try {
        const res = await fetch(apiPath("api/v1/problems"), { signal });
        if (res.status === 401) {
          invalidateSession();
          return;
        }
        if (!res.ok) {
          throw new Error(await res.text());
        }
        setProblems(await res.json());
        setError(null);
      } catch (err) {
        if ((err as Error)?.name === "AbortError") return;
        setError(t("Error loading data"));
      }
    },
    [t, invalidateSession],
  );

  useEffect(() => {
    const controller = new AbortController();
    fetchProblems(controller.signal);
    const id = setInterval(
      () => fetchProblems(controller.signal),
      POLL_INTERVAL_MS,
    );
    return () => {
      controller.abort();
      clearInterval(id);
    };
  }, [fetchProblems]);

  return (
    <main className="px-4 pb-10">
      <Card>
        <CardHeader>
          <CardTitle>{t("Problems")}</CardTitle>
        </CardHeader>
        <CardContent>
          {error && (
            <Alert variant="destructive" className="mb-4">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          {problems === null ? (
            !error && (
              <div className="py-10 text-center text-muted-foreground">
                {t("Loading...")}
              </div>
            )
          ) : (
            <ProblemsTable problems={problems} />
          )}
        </CardContent>
      </Card>
    </main>
  );
};

const problemTableFeatures = tableFeatures({
  rowSortingFeature,
  sortedRowModel: createSortedRowModel(),
  sortFns,
});

const ProblemsTable: FC<{ problems: Problem[] }> = ({ problems }) => {
  const { t } = useTranslation();
  const { getName } = useLocale();
  const [sorting, setSorting] = useState<SortingState>([
    { id: "last_seen_at", desc: false }, // longest silent first
  ]);

  const columns = useMemo<ColumnDef<typeof problemTableFeatures, Problem>[]>(
    () => [
      {
        accessorKey: "vdev_name",
        header: ({ column }) => (
          <SortHeader column={column} label={t("Device")} />
        ),
        cell: ({ row }) => (
          <span className="font-mono text-xs">{row.original.vdev_name}</span>
        ),
      },
      {
        id: "room",
        accessorFn: (p) =>
          getName(p.room_localized_name, p.room_id ?? "") || "",
        header: ({ column }) => (
          <SortHeader column={column} label={t("Room")} />
        ),
        cell: ({ getValue }) =>
          (getValue() as string) || (
            <span className="text-muted-foreground">—</span>
          ),
      },
      {
        id: "problem",
        accessorFn: (p) => p.kind,
        header: ({ column }) => (
          <SortHeader column={column} label={t("Problem")} />
        ),
        cell: ({ row }) => t(problemDescriptions[row.original.kind]),
      },
      {
        accessorKey: "last_seen_at",
        header: ({ column }) => (
          <SortHeader column={column} label={t("Last seen")} />
        ),
        cell: ({ row }) => {
          const date = new Date(row.original.last_seen_at);
          return (
            <span title={date.toLocaleString()} className="whitespace-nowrap">
              {t("{{time}} ago", { time: formatDistanceToNowStrict(date) })}
            </span>
          );
        },
      },
    ],
    [t, getName],
  );

  const table = useTable({
    features: problemTableFeatures,
    data: problems,
    columns,
    state: { sorting },
    onSortingChange: setSorting,
  });

  if (problems.length === 0) {
    return (
      <div className="py-10 text-center text-muted-foreground">
        {t("No problems detected.")}
      </div>
    );
  }

  return (
    <Table>
      <TableHeader>
        {table.getHeaderGroups().map((hg) => (
          <TableRow key={hg.id}>
            {hg.headers.map((header) => (
              <TableHead key={header.id}>
                {header.isPlaceholder
                  ? null
                  : flexRender(
                      header.column.columnDef.header,
                      header.getContext(),
                    )}
              </TableHead>
            ))}
          </TableRow>
        ))}
      </TableHeader>
      <TableBody>
        {table.getRowModel().rows.map((row) => (
          <TableRow key={row.id}>
            {row.getAllCells().map((cell) => (
              <TableCell key={cell.id} className="whitespace-normal">
                {flexRender(cell.column.columnDef.cell, cell.getContext())}
              </TableCell>
            ))}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
};

// eslint-disable-next-line @typescript-eslint/no-explicit-any
const SortHeader: FC<{ column: any; label: string }> = ({ column, label }) => {
  const sorted = column.getIsSorted();
  return (
    <Button
      variant="ghost"
      size="sm"
      className="-ml-2 h-8 data-[state=open]:bg-accent"
      onClick={() => column.toggleSorting(sorted === "asc")}
    >
      <span>{label}</span>
      {sorted === "asc" ? (
        <ArrowUp className="ml-1 h-3.5 w-3.5" />
      ) : sorted === "desc" ? (
        <ArrowDown className="ml-1 h-3.5 w-3.5" />
      ) : (
        <ChevronsUpDown className="ml-1 h-3.5 w-3.5 opacity-50" />
      )}
    </Button>
  );
};
