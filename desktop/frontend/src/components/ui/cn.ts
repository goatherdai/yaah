export type ClassValue = string | false | null | undefined;

/** Join the truthy class fragments without adding a classname dependency. */
export function cn(...values: ClassValue[]): string {
  return values.filter(Boolean).join(" ");
}
