import { useI18n } from '../../i18n';
import { api } from '../../lib/api';
import { useLoader } from '../../lib/hooks';
import { formatDateTime } from '../../lib/format';
import type { SecurityEntry, SecurityInfo } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Loading } from '../../components/ui';

type Kind = 'account' | 'ip';

/** Login protection: the IP the server sees, locked accounts and banned IPs, with unlock buttons. */
export function SecuritySection() {
  const { t, locale } = useI18n();
  const { run } = useFeedback();
  const security = useLoader(() => api.get<SecurityInfo>('admin/security'));

  const clear = (kind: Kind, entry: SecurityEntry) =>
    void run(async () => {
      await api.delete(`admin/security/${kind}/${encodeURIComponent(entry.key)}`);
      await security.reload();
    });

  const renderList = (kind: Kind, entries: SecurityEntry[]) => {
    if (entries.length === 0) {
      return <p className="muted small">{kind === 'account' ? t('security.noAccounts') : t('security.noIps')}</p>;
    }
    return (
      <ul className="cards">
        {entries.map((entry) => {
          const locked = entry.lockedUntil ? new Date(entry.lockedUntil) : undefined;
          const lockedText = locked
            ? t(kind === 'account' ? 'security.lockedUntil' : 'security.bannedUntil', { date: formatDateTime(locked, locale) })
            : t(kind === 'account' ? 'security.notLocked' : 'security.notBanned');
          return (
            <li key={entry.key} className="card user-card">
              <div className="row-text">
                <strong>{entry.key}</strong>
                <span className="muted small">
                  {t('security.failures', { count: entry.failures })} · {lockedText}
                </span>
              </div>
              <div className="user-actions">
                <button type="button" className="button" onClick={() => clear(kind, entry)}>
                  {kind === 'account' ? t('security.unlock') : t('security.unban')}
                </button>
              </div>
            </li>
          );
        })}
      </ul>
    );
  };

  const info = security.data;
  return (
    <>
      <h2 className="section-title">{t('security.title')}</h2>
      {security.loading && <Loading />}
      {info && (
        <>
          <div className="card form-card">
            <p>{t('security.yourIp', { ip: info.yourIp })}</p>
            <p>{t('security.header', { header: info.clientIpHeader || t('security.headerNotSet') })}</p>
            <p className="muted small">{t('security.hint')}</p>
          </div>
          <h3 className="section-subtitle">{t('security.accounts')}</h3>
          {renderList('account', info.accounts)}
          <h3 className="section-subtitle">{t('security.ips')}</h3>
          {renderList('ip', info.ips)}
        </>
      )}
    </>
  );
}
