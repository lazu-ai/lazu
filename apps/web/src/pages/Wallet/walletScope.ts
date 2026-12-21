/* Whose wallet the statement and print pages read: the account's own, or,
 * with the projects switch on, the current project's (its owner's ledger).
 * The account line every piece of evidence carries comes from the signed-in
 * user. */
import { NS, type WalletAccount, type WalletEventRow } from './WalletView';
import { useSession } from '../../context/User';
import { useProject } from '../../features/projects/ProjectContext';
import type { LedgerMovement } from './walletStatement';
import type { TFunction } from 'i18next';

export function useWalletScope(): {
  account: WalletAccount;
  projectId?: string;
  loading: boolean;
} {
  const project = useProject();
  const session = useSession();
  const user = session.user as
    | { id?: number | string; display_name?: string; username?: string }
    | null
    | undefined;
  return {
    account: {
      id: user?.id ? String(user.id) : '—',
      name: String(user?.display_name || user?.username || ''),
    },
    loading: project.loading,
    projectId:
      project.enabled && project.current ? project.current.id : undefined,
  };
}

/** The sentence a movement explains itself with. */
export const movementNote = (move: LedgerMovement, t: TFunction) => {
  if (move.kind === 'bonus')
    return ['signup', 'topup', 'referral'].includes(move.source)
      ? t(`${NS}.bonus.${move.source}`)
      : '';
  if (move.kind === 'payment_reversal') return t(`${NS}.reversal.plain`);
  if (move.kind === 'topup') return '';
  return move.note;
};

/** A ledger movement as the record dialog takes it. */
export const eventRowFromMovement = (
  move: LedgerMovement,
  t: TFunction,
): WalletEventRow | null =>
  move.kind === 'topup'
    ? null
    : {
        deltaUSD: move.delta,
        id: move.id,
        kind: move.kind,
        note: movementNote(move, t),
        when: move.at,
      };
