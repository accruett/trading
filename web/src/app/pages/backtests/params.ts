import { StrategyField } from './backtests.service';

/** One saved param, ready to show. */
export interface ParamText {
  label: string;
  value: string;
}

/**
 * Saved params with the strategy's own labels, in its field order: "Source
 * Close", not "Source 3". A param without a field (the strategy changed since)
 * comes last, as it was saved.
 */
export function describeParams(
  params: Record<string, unknown>,
  fields: readonly StrategyField[],
): ParamText[] {
  const known = fields
    .filter((f) => f.name in params)
    .map((f) => {
      const value = params[f.name];
      const option = f.options?.find((o) => o.value === value);
      return { label: f.label, value: option?.label ?? String(value) };
    });
  const rest = Object.entries(params)
    .filter(([name]) => !fields.some((f) => f.name === name))
    .map(([name, value]) => ({ label: name, value: String(value) }));
  return [...known, ...rest];
}
