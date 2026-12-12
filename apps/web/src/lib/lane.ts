type PublicLane = 'stable' | 'agent';

export const canonicalLane = (value?: string | null): string => {
  const lane = String(value ?? '')
    .trim()
    .toLowerCase();
  switch (lane) {
    case '':
    case 'default':
    case 'auto':
      return 'stable';
    default:
      return lane;
  }
};

export const publicLane = (value?: string | null): PublicLane =>
  canonicalLane(value) === 'agent' ? 'agent' : 'stable';
