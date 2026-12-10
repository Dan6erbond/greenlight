/**
 * The palette file categories pick their colour from, in the swatch picker's
 * order, yellow first. Each tone is a theme token (`--category-<tone>` in
 * index.css, defined for light and dark), so components never use raw
 * palette classes. The names match Go's store.CategoryColors.
 */
export const categoryColors = ["yellow", "orange", "pink", "purple", "blue", "teal", "green", "gray"] as const;

export type CategoryColor = (typeof categoryColors)[number];

/** The colour's name as the swatch picker announces it. */
export const categoryColorLabels: Record<CategoryColor, string> = {
  yellow: "Yellow",
  orange: "Orange",
  pink: "Pink",
  purple: "Purple",
  blue: "Blue",
  teal: "Teal",
  green: "Green",
  gray: "Gray",
};

/** Background classes, spelled out so Tailwind finds them. */
export const categoryBg: Record<CategoryColor, string> = {
  yellow: "bg-category-yellow",
  orange: "bg-category-orange",
  pink: "bg-category-pink",
  purple: "bg-category-purple",
  blue: "bg-category-blue",
  teal: "bg-category-teal",
  green: "bg-category-green",
  gray: "bg-category-gray",
};

/** Text (and SVG stroke through currentColor) classes. */
export const categoryText: Record<CategoryColor, string> = {
  yellow: "text-category-yellow",
  orange: "text-category-orange",
  pink: "text-category-pink",
  purple: "text-category-purple",
  blue: "text-category-blue",
  teal: "text-category-teal",
  green: "text-category-green",
  gray: "text-category-gray",
};

/** The colour as a palette tone; an unknown one (from a newer version) shows as gray. */
export function asCategoryColor(color: string): CategoryColor {
  return (categoryColors as readonly string[]).includes(color) ? (color as CategoryColor) : "gray";
}
