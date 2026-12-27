import { useMemo, useState } from "react";
import type { FormEvent } from "react";
import type { CatalogOption, CatalogSection, DeviceSettings } from "../types";
import { Button, FieldRow, FineTune, Select, TextInput } from "../components/ui";
import { isFine } from "./fineTune";
import {
  initialSectionValues,
  isOptionVisible,
  resolveRefOptions,
  validateSectionDraft,
  validateSectionOption,
} from "./sectionUtils";
import { usePlain } from "../useUIPrefs";

function optionChoices(
  opt: CatalogOption,
  settings: DeviceSettings | null,
  currentValue: string,
): { value: string; label: string; disabled?: boolean }[] {
  if (opt.ref) {
    const refChoices = resolveRefOptions(settings, opt.ref);
    const base = opt.required ? [] : [{ value: "", label: "Default (any)" }];
    const withCurrent =
      currentValue && !refChoices.some((c) => c.value === currentValue)
        ? [{ value: currentValue, label: `${currentValue} (current)` }]
        : [];
    return [...base, ...withCurrent, ...refChoices];
  }
  const vals = opt.options ?? [];
  const list = vals.map((v) => ({
    value: v,
    label: opt.words?.[v] ?? v,
  }));
  // An optional choice with no default can be left unset; without this entry the list
  // shows its first item as if it were picked, and a user thinks "ext4" is the answer.
  if (opt.kind === "enum" && !opt.required && !opt.default && !vals.includes("")) {
    return [{ value: "", label: "Not set (device default)" }, ...list];
  }
  return list;
}

export default function SectionForm({
  section,
  settings,
  submitLabel,
  initialValues,
  onSubmit,
  onCancel,
}: {
  section: CatalogSection;
  settings: DeviceSettings | null;
  submitLabel: string;
  initialValues?: Record<string, string>;
  onSubmit: (values: Record<string, string>, name?: string) => void;
  onCancel: () => void;
}) {
  const plain = usePlain();
  const [values, setValues] = useState<Record<string, string>>(() => {
    const base = initialSectionValues(section);
    // Editing: an unset choice-from-list option (a rule with no zone) means "any", not the
    // add-form default; keep it unset so saving does not write a zone the rule never had.
    if (initialValues) {
      for (const opt of section.options) {
        if (opt.ref && !opt.required && !(opt.name in initialValues)) delete base[opt.name];
      }
    }
    return { ...base, ...initialValues };
  });
  const [name, setName] = useState("");
  const [nameTouched, setNameTouched] = useState(false);
  const askName = Boolean(section.name_label) && !initialValues;
  const nameError =
    askName && !/^[a-z][a-z0-9_]{0,14}$/.test(name)
      ? "Use 1 to 15 lower-case letters, digits or underscores, starting with a letter"
      : "";
  const [touched, setTouched] = useState<Record<string, boolean>>({});
  // dirty tracks fields the user actually changed, so an edit can clear an option
  // (send "") without clearing every other empty field.
  const [dirty, setDirty] = useState<Record<string, boolean>>({});
  const errors = useMemo(() => validateSectionDraft(section, values), [section, values]);
  const visibleOptions = useMemo(
    () => section.options.filter((opt) => isOptionVisible(opt, values)),
    [section.options, values],
  );

  function setValue(name: string, next: string) {
    setTouched((prev) => ({ ...prev, [name]: true }));
    setDirty((prev) => ({ ...prev, [name]: true }));
    setValues((prev) => {
      const updated = { ...prev, [name]: next };
      // Clear options whose Depends condition became false so hidden values are never submitted.
      for (const opt of section.options) {
        if (!isOptionVisible(opt, updated)) updated[opt.name] = "";
      }
      return updated;
    });
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    const allTouched: Record<string, boolean> = {};
    for (const opt of visibleOptions) allTouched[opt.name] = true;
    setTouched(allTouched);
    setNameTouched(true);
    if (Object.keys(errors).length > 0 || nameError) return;
    const cleaned: Record<string, string> = {};
    for (const opt of visibleOptions) {
      const val = (values[opt.name] ?? "").trim();
      if (val !== "") {
        cleaned[opt.name] = val;
        continue;
      }
      // An edit clears an option only when the user emptied a value that was set.
      const before = initialValues?.[opt.name] ?? "";
      if (dirty[opt.name] && before !== "") cleaned[opt.name] = "";
    }
    onSubmit(cleaned, askName ? name : undefined);
  }

  const fine = visibleOptions.filter(isFine);

  function renderOption(opt: CatalogOption) {
    const val = values[opt.name] ?? "";
    const err = touched[opt.name] ? validateSectionOption(opt, val) : "";
    const help = err ? `${err}. ${opt.help}` : opt.help;
    const isDropdown = Boolean(opt.ref) || opt.kind === "enum" || opt.kind === "bool";
    return (
      <FieldRow
        key={opt.name}
        label={opt.label}
        help={help}
        technical={`${section.package}.${section.type}.${opt.name}`}
        showTechnical={!plain || isFine(opt)}
        state={err ? "edited" : undefined}
        render={({ controlId, describedBy }) =>
          isDropdown ? (
            <Select
              id={controlId}
              ariaLabel={opt.label}
              ariaDescribedBy={describedBy}
              value={val}
              invalid={Boolean(err)}
              onChange={(next) => setValue(opt.name, next)}
              options={optionChoices(opt, settings, val)}
            />
          ) : (
            <TextInput
              id={controlId}
              ariaLabel={opt.label}
              ariaDescribedBy={describedBy}
              type={opt.kind === "int" ? "number" : "text"}
              placeholder={opt.placeholder}
              invalid={Boolean(err)}
              value={val}
              onChange={(next) => setValue(opt.name, next)}
            />
          )
        }
      />
    );
  }

  return (
    <form className="settings-batch-editor" onSubmit={handleSubmit}>
      {askName && (
        <FieldRow
          label={section.name_label ?? "Name"}
          help={
            nameTouched && nameError
              ? `${nameError}. ${section.name_help ?? ""}`
              : (section.name_help ?? "")
          }
          state={nameTouched && nameError ? "edited" : undefined}
          render={({ controlId, describedBy }) => (
            <TextInput
              id={controlId}
              ariaLabel={section.name_label ?? "Name"}
              ariaDescribedBy={describedBy}
              invalid={nameTouched && Boolean(nameError)}
              value={name}
              onChange={(next) => {
                setNameTouched(true);
                setName(next);
              }}
            />
          )}
        />
      )}
      {visibleOptions.filter((o) => !isFine(o)).map(renderOption)}
      {fine.length > 0 && (
        <FineTune
          items={fine.map((o) => o.label)}
          count={
            fine.filter(
              (o) => (values[o.name] ?? "") !== "" && values[o.name] !== (o.default ?? ""),
            ).length
          }
          countWord="changed"
          force={fine.some((o) => touched[o.name] && errors[o.name])}
        >
          {fine.map(renderOption)}
        </FineTune>
      )}
      <div className="tools">
        <Button
          variant="primary"
          type="submit"
          disabled={Object.keys(errors).length > 0 || Boolean(nameError)}
        >
          {submitLabel}
        </Button>
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
