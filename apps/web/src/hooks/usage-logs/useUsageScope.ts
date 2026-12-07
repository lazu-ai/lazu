import { useSearchParams } from 'react-router-dom';
import { useConsoleScope } from '../../context/ConsoleScope';

/** Lists and detail pages must resolve the same explicit drilldown scope. */
export function useUsageScope() {
  const { activeScope, availableScopes } = useConsoleScope();
  const [searchParams] = useSearchParams();
  const explicitScope = searchParams.get('scope');
  /* An operator reads the whole platform by default. Their own records are
     a choice made in the address (scope=self), and a shared project picked
     as the active scope shows that project; their own default project does
     not narrow the view. */
  const sharedProject =
    activeScope.plane === 'customer' && Boolean(activeScope.project?.isShared);
  const admin =
    !searchParams.get('project_id') &&
    (explicitScope === 'platform' ||
      (explicitScope !== 'self' && !sharedProject)) &&
    availableScopes.some((scope) => scope.plane === 'platform');
  return { activeScope, admin };
}
