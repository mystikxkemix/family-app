import { useI18n } from '../../i18n';
import { useErrorText } from '../../components/Feedback';

/** A failed load, with a button to try again. */
export function LoadError({ error, onRetry }: { error: unknown; onRetry: () => Promise<void> }) {
  const { t } = useI18n();
  const errorText = useErrorText();
  return (
    <div className="card form-card">
      <p className="warning">{errorText(error)}</p>
      <button type="button" className="button" onClick={() => void onRetry()}>
        {t('downloads.retry')}
      </button>
    </div>
  );
}
