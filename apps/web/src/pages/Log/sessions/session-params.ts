/** The list's own address keys. The other view reads none of them, and
 *  leaving the list drops them all. */
export const SESSION_PARAMS = {
  agent: 'agent',
  key: 'token',
  open: 'open',
  page: 'page',
  search: 'search',
  state: 'state',
  user: 'user',
} as const;
