/* The two builtin lanes have one public name each, "stable" and "agent".
 * The API still sends older names in places (the stored slugs "direct" and
 * "cheap", the catalog key "eco"); read every lane value through here so
 * the console only ever handles the public names. */
type PublicLane = 'stable' | 'agent';

export const publicLane = (value?: string | null): PublicLane => {
  const lane = String(value ?? '')
    .trim()
    .toLowerCase();
  return lane === 'agent' || lane === 'eco' || lane === 'cheap'
    ? 'agent'
    : 'stable';
};
