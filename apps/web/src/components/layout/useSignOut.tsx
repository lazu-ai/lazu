/* Signing out, behind one confirmation. The account menu, the sidebar's
 * footer and the phone sheets all offer it; each renders the dialog this
 * returns and calls `requestSignOut` from its own control. */
import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { useSession } from '../../context/User';
import { API } from '../../helpers/api';
import { Button } from '../ui/button';
import { Modal } from '../ui/modal';

export function useSignOut() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const userSession = useSession();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);

  const signOut = useCallback(async () => {
    setBusy(true);
    try {
      await API.get('/api/user/logout');
    } catch {
      // The session may already be gone server-side; the cleanup below is
      // what signs this browser out.
    }
    userSession.signOut();
    localStorage.removeItem('user');
    setBusy(false);
    setOpen(false);
    navigate('/login');
  }, [navigate, userSession]);

  const label = t('session.confirmLogout', { defaultValue: '退出' });

  const signOutDialog = (
    <Modal
      footer={
        <>
          <Button onClick={() => setOpen(false)} variant='secondary'>
            {t('common.cancel', { defaultValue: '取消' })}
          </Button>
          <Button
            loading={busy}
            onClick={() => void signOut()}
            variant='danger'
          >
            {label}
          </Button>
        </>
      }
      onOpenChange={setOpen}
      open={open}
      title={t('session.signOutTitle', { defaultValue: '退出登录？' })}
    />
  );

  return {
    requestSignOut: useCallback(() => setOpen(true), []),
    signOutDialog,
  };
}
