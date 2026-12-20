import { useState } from "react";
import type { ReactNode } from "react";
import { ArrowDown, ArrowUp, ExternalLink, Pencil, Plus, Trash2 } from "lucide-react";
import { navigate } from "../nav";
import type { CatalogSection, DeviceSettings, PendingSectionOp } from "../types";
import { Button, Callout, Card, Drawer } from "../components/ui";
import SectionForm from "./SectionForm";
import { isUnusedMwan3StockSection } from "./dualWanModel";
import { isSectionRef, reorderIds, sectionOpConflictReason, sectionRowTitle } from "./sectionUtils";

function describeSectionOptions(
  section: CatalogSection,
  options: { name: string; value?: string }[],
): string {
  const parts: string[] = [];
  for (const opt of section.options) {
    if (opt.name === section.title_from) continue;
    const raw = options.find((o) => o.name === opt.name)?.value;
    if (!raw) continue;
    const word = opt.words?.[raw] ?? raw;
    parts.push(`${opt.label}: ${word}`);
  }
  return parts.join(" · ");
}

export default function SectionList({
  section,
  settings,
  simple = false,
  role,
  busy,
  sectionOps,
  onQueueOp,
  onRemoveQueuedOp,
  titleOverride,
  subtitleOverride,
  addLabel,
  emptyState,
  className,
}: {
  section: CatalogSection;
  settings: DeviceSettings;
  simple?: boolean;
  role: string;
  busy: boolean;
  sectionOps: PendingSectionOp[];
  onQueueOp: (op: PendingSectionOp) => void;
  onRemoveQueuedOp: (id: string) => void;
  titleOverride?: string;
  subtitleOverride?: string;
  addLabel?: string;
  emptyState?: ReactNode;
  className?: string;
}) {
  const [addOpen, setAddOpen] = useState(false);
  const [editRow, setEditRow] = useState<{
    id: string;
    title: string;
    values: Record<string, string>;
  } | null>(null);

  if (section.owner_link) {
    const link = section.owner_link;
    return (
      <Callout tone="info" title={section.label}>
        <p>{link.help || section.help}</p>
        <div className="tools">
          <Button
            size="sm"
            variant="secondary"
            icon={<ExternalLink size={14} />}
            onClick={() => navigate(link.path)}
          >
            {link.label}
          </Button>
        </div>
      </Callout>
    );
  }

  const pkg = settings.packages[section.package];
  const rawRows = pkg?.sections.filter((s) => s.type === section.type) ?? [];
  const pendingDeletes = new Set(
    sectionOps
      .filter((o) => o.op === "delete_section" && o.config === section.package && o.section)
      .map((o) => o.section!),
  );
  const pendingReorder = sectionOps.find(
    (o) =>
      o.op === "reorder" &&
      o.config === section.package &&
      o.section_type === section.type &&
      o.order,
  );
  const pendingAdds = sectionOps.filter(
    (o) =>
      o.op === "add_section" && o.config === section.package && o.section_type === section.type,
  );
  const pendingEdits = sectionOps.filter(
    (o) =>
      o.op === "edit_section" && o.config === section.package && o.section_type === section.type,
  );

  let visibleRows = rawRows.filter(
    (r) =>
      !pendingDeletes.has(r.name) &&
      !(section.package === "mwan3" && isUnusedMwan3StockSection(settings, section.type, r)),
  );
  if (pendingReorder?.order) {
    const byId = new Map(visibleRows.map((r) => [r.name, r]));
    const ordered = pendingReorder.order
      .map((id) => byId.get(id))
      .filter((r): r is NonNullable<typeof r> => Boolean(r));
    const extras = visibleRows.filter((r) => !pendingReorder.order!.includes(r.name));
    visibleRows = [...ordered, ...extras];
  }

  const realIDs = visibleRows.map((r) => r.name);
  const allRealIDs = realIDs.length > 0 && realIDs.every(isSectionRef);
  const canEdit = role === "admin" && !busy;
  const addConflict = sectionOpConflictReason(
    sectionOps,
    "add_section",
    section.package,
    section.type,
  );
  const deleteConflict = sectionOpConflictReason(
    sectionOps,
    "delete_section",
    section.package,
    section.type,
  );
  const reorderConflict = sectionOpConflictReason(
    sectionOps,
    "reorder",
    section.package,
    section.type,
  );

  function queueAdd(values: Record<string, string>, name?: string) {
    const label = name || values[section.title_from] || `New ${section.singular}`;
    onQueueOp({
      id: `add:${section.package}.${section.type}:${Date.now()}:${Math.random().toString(36).slice(2, 6)}`,
      op: "add_section",
      config: section.package,
      section: name || undefined,
      section_type: section.type,
      values,
      summary: `Add ${section.singular} “${label}”`,
    });
    setAddOpen(false);
  }

  function queueDelete(sectionId: string, title: string) {
    onQueueOp({
      id: `del:${section.package}.${sectionId}`,
      op: "delete_section",
      config: section.package,
      section: sectionId,
      section_type: section.type,
      summary: `Delete ${section.singular} “${title}”`,
    });
  }

  function queueEdit(id: string, title: string, values: Record<string, string>) {
    onQueueOp({
      id: `edit:${section.package}.${id}`,
      op: "edit_section",
      config: section.package,
      section: id,
      section_type: section.type,
      values,
      summary: `Edit ${section.singular} “${title}”`,
    });
    setEditRow(null);
  }

  function queueMove(index: number, direction: "up" | "down") {
    const nextOrder = reorderIds(realIDs, index, direction);
    if (nextOrder === realIDs) return;
    onQueueOp({
      id: `order:${section.package}.${section.type}`,
      op: "reorder",
      config: section.package,
      section_type: section.type,
      order: nextOrder,
      summary: `Reorder ${section.label.toLowerCase()}`,
    });
  }

  return (
    <Card
      className={className}
      title={titleOverride ?? section.label}
      subtitle={subtitleOverride ?? section.help}
      action={
        canEdit && section.can_add ? (
          <Button
            size="sm"
            variant="secondary"
            icon={<Plus size={14} />}
            disabled={Boolean(addConflict)}
            title={addConflict || `Add ${section.singular}`}
            onClick={() => setAddOpen(true)}
          >
            {addLabel ?? `Add ${section.singular}`}
          </Button>
        ) : undefined
      }
    >
      {visibleRows.length === 0 && pendingAdds.length === 0 ? (
        (emptyState ?? (
          <p className="empty-line">No {section.label.toLowerCase()} configured yet.</p>
        ))
      ) : (
        <div className="settings-fields">
          {visibleRows.map((row, idx) => {
            const title = sectionRowTitle(section, row);
            const summary = describeSectionOptions(section, row.options);
            const hasRealId = isSectionRef(row.name);
            const queuedEdit = pendingEdits.find((o) => o.section === row.name);
            return (
              <div className="settings-field" key={row.name}>
                <div className="settings-section-title">
                  <b>{title}</b>
                  {!simple && <code>{`${section.package}.${row.name}`}</code>}
                </div>
                {summary && <small>{summary}</small>}
                {queuedEdit && (
                  <small>
                    {queuedEdit.summary} (queued){" "}
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => onRemoveQueuedOp(queuedEdit.id)}
                    >
                      Remove
                    </Button>
                  </small>
                )}
                {canEdit && (
                  <div className="tools">
                    {section.ordered && realIDs.length > 1 && (
                      <>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<ArrowUp size={14} />}
                          ariaLabel={`Move ${title} up`}
                          disabled={!allRealIDs || idx === 0 || Boolean(reorderConflict)}
                          title={
                            !allRealIDs
                              ? "Refresh settings from the device"
                              : reorderConflict || "Move up"
                          }
                          onClick={() => queueMove(idx, "up")}
                        >
                          Up
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          icon={<ArrowDown size={14} />}
                          ariaLabel={`Move ${title} down`}
                          disabled={
                            !allRealIDs ||
                            idx === visibleRows.length - 1 ||
                            Boolean(reorderConflict)
                          }
                          title={
                            !allRealIDs
                              ? "Refresh settings from the device"
                              : reorderConflict || "Move down"
                          }
                          onClick={() => queueMove(idx, "down")}
                        >
                          Down
                        </Button>
                      </>
                    )}
                    {section.options.length > 0 && (
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Pencil size={14} />}
                        ariaLabel={`Edit ${title}`}
                        disabled={!hasRealId || Boolean(queuedEdit) || pendingDeletes.has(row.name)}
                        title={!hasRealId ? "Refresh settings from the device" : "Edit in basket"}
                        onClick={() =>
                          setEditRow({
                            id: row.name,
                            title,
                            values: Object.fromEntries(
                              row.options
                                .filter((o) => o.value !== undefined)
                                .map((o) => [o.name, (o.value ?? "").replace(/\s*\n\s*/g, " ")]),
                            ),
                          })
                        }
                      >
                        Edit
                      </Button>
                    )}
                    {section.can_delete && (
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<Trash2 size={14} />}
                        ariaLabel={`Delete ${title}`}
                        disabled={!hasRealId || Boolean(deleteConflict) || Boolean(queuedEdit)}
                        title={
                          !hasRealId
                            ? "Refresh settings from the device"
                            : deleteConflict ||
                              (queuedEdit
                                ? "Remove the queued edit first"
                                : "Queue deletion in basket")
                        }
                        onClick={() => queueDelete(row.name, title)}
                      >
                        Delete
                      </Button>
                    )}
                  </div>
                )}
              </div>
            );
          })}
          {pendingAdds.map((add) => (
            <div className="settings-field" key={add.id}>
              <div className="settings-section-title">
                <b>{add.summary}</b>
                <small>Queued in basket</small>
              </div>
              <div className="tools">
                <Button size="sm" variant="ghost" onClick={() => onRemoveQueuedOp(add.id)}>
                  Remove
                </Button>
              </div>
            </div>
          ))}
        </div>
      )}
      {addOpen && (
        <Drawer title={`Add ${section.singular}`} onClose={() => setAddOpen(false)}>
          <SectionForm
            section={section}
            settings={settings}
            simple={simple}
            submitLabel={`Add to basket`}
            onSubmit={queueAdd}
            onCancel={() => setAddOpen(false)}
          />
        </Drawer>
      )}
      {editRow && (
        <Drawer title={`Edit ${section.singular}`} onClose={() => setEditRow(null)}>
          <SectionForm
            section={section}
            settings={settings}
            simple={simple}
            submitLabel="Save to basket"
            initialValues={editRow.values}
            onSubmit={(values) => queueEdit(editRow.id, editRow.title, values)}
            onCancel={() => setEditRow(null)}
          />
        </Drawer>
      )}
    </Card>
  );
}
