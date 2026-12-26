import type { CatalogSection, SettingField } from "../types";

// isFine says whether the catalog puts a field, section or option in the Fine-tune section.
export const isFine = (x: { level?: string }) => x.level === "advanced";

export const fieldNames = (fields: SettingField[]) => fields.map((f) => f.label);
export const sectionNames = (sections: CatalogSection[]) => sections.map((s) => s.label);
