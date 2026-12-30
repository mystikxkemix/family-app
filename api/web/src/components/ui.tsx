import { createContext, useContext, useEffect, useId, useLayoutEffect, useRef, type FormEvent, type HTMLAttributes, type ReactNode } from 'react';
import { Icon, type IconName } from './Icon';
import { useI18n } from '../i18n';
import { navigate, usePath } from '../lib/hooks';

/**
 * Paths of the pages that live under the phone "More" tab. Set by the shell.
 * Their header gets a "‹ More" link on phones (hidden on desktop).
 */
export const MorePathsContext = createContext<ReadonlySet<string>>(new Set());

/**
 * Page title with optional actions on the right.
 * On phones this is the iOS navigation bar: large title, or (with `onBack`)
 * a small centered title and a "‹ <backLabel>" link.
 */
export function PageHeader({
  title,
  actions,
  onBack,
  backLabel,
}: {
  title: string;
  actions?: ReactNode;
  onBack?: () => void;
  /** Name of the parent page, shown next to the back arrow on phones. */
  backLabel?: string;
}) {
  const { t } = useI18n();
  const path = usePath();
  const underMore = useContext(MorePathsContext).has(path);
  const showBack = onBack ?? (underMore ? () => navigate('/more') : undefined);
  const label = onBack ? (backLabel ?? t('common.back')) : t('nav.more');
  return (
    <header className={`page-header${showBack ? ' has-back' : ''}${onBack ? '' : ' back-phone-only'}`}>
      {showBack && (
        <button type="button" className="icon-button back-button" onClick={showBack} aria-label={label}>
          <Icon name="back" />
          <span className="back-label">{label}</span>
        </button>
      )}
      <h1>{title}</h1>
      <div className="page-actions">{actions}</div>
    </header>
  );
}

/** A button with an icon and a label (the label is hidden on small screens if compact). */
export function IconButton({
  icon,
  label,
  onClick,
  compact = false,
  kind = 'plain',
  disabled,
}: {
  icon: IconName;
  label: string;
  onClick: () => void;
  compact?: boolean;
  kind?: 'plain' | 'primary' | 'danger';
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      className={`button button-${kind}${compact ? ' button-compact' : ''}`}
      onClick={onClick}
      aria-label={label}
      title={label}
      disabled={disabled}
    >
      <Icon name={icon} size={18} />
      <span className="button-label">{label}</span>
    </button>
  );
}

/** Tabs like the iOS segmented picker. */
export function Segmented<T extends string>({
  value,
  options,
  onChange,
  label,
}: {
  value: T;
  options: { value: T; label: string }[];
  onChange: (value: T) => void;
  label: string;
}) {
  return (
    <div className="segmented" role="tablist" aria-label={label}>
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          role="tab"
          aria-selected={option.value === value}
          className={option.value === value ? 'selected' : ''}
          onClick={() => onChange(option.value)}
        >
          {option.label}
        </button>
      ))}
    </div>
  );
}

export function EmptyState({ icon, title, body, action }: { icon: IconName; title: string; body: string; action?: ReactNode }) {
  return (
    <div className="empty">
      <Icon name={icon} size={44} />
      <h2>{title}</h2>
      <p>{body}</p>
      {action}
    </div>
  );
}

export function Loading() {
  const { t } = useI18n();
  return <p className="muted center">{t('common.loading')}</p>;
}

/**
 * A modal form. Esc and the backdrop close it; submitting calls onSubmit.
 * The submit button is disabled while `busy` or when `canSubmit` is false.
 * While `locked` (something is being sent) it cannot be closed at all.
 */
export function Modal({
  title,
  children,
  onClose,
  onSubmit,
  submitLabel,
  canSubmit = true,
  busy = false,
  footer,
  closeLabel,
  locked = false,
  className,
}: {
  title: string;
  children: ReactNode;
  onClose: () => void;
  onSubmit?: () => void;
  submitLabel?: string;
  canSubmit?: boolean;
  busy?: boolean;
  footer?: ReactNode;
  /** Label of the close button of a modal without onSubmit ("Close" by default). */
  closeLabel?: string;
  locked?: boolean;
  className?: string;
}) {
  const { t } = useI18n();
  const titleId = useId();
  const panel = useRef<HTMLFormElement>(null);
  const dismiss = () => {
    if (!locked) onClose();
  };
  // The latest one, so the effect below runs only once (focus stays put).
  const close = useRef(dismiss);
  close.current = dismiss;

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') close.current();
    };
    window.addEventListener('keydown', onKey);
    panel.current?.querySelector<HTMLElement>('.modal-body :is(input, textarea, select, button)')?.focus();
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (onSubmit && canSubmit && !busy) onSubmit();
  };

  return (
    <div className="backdrop" onMouseDown={(event) => event.target === event.currentTarget && dismiss()}>
      <form ref={panel} className={className ? `modal ${className}` : 'modal'} role="dialog" aria-modal="true" aria-labelledby={titleId} onSubmit={submit}>
        {/* Phone sheet bar (Cancel / title / Save); hidden on desktop. */}
        <div className={`sheet-bar${onSubmit ? '' : ' read-only'}`}>
          <button type="button" className="sheet-cancel" onClick={dismiss} disabled={locked}>
            {onSubmit ? t('common.cancel') : (closeLabel ?? t('common.close'))}
          </button>
          <h2 id={titleId}>{title}</h2>
          {onSubmit && (
            <button type="submit" className="sheet-confirm" disabled={!canSubmit || busy}>
              {submitLabel ?? t('common.save')}
            </button>
          )}
        </div>
        <div className="modal-body">{children}</div>
        <div className="modal-footer">
          {footer}
          <span className="spacer" />
          <button type="button" className="button modal-cancel" onClick={dismiss} disabled={locked}>
            {onSubmit ? t('common.cancel') : (closeLabel ?? t('common.close'))}
          </button>
          {onSubmit && (
            <button type="submit" className="button button-primary modal-submit" disabled={!canSubmit || busy}>
              {submitLabel ?? t('common.save')}
            </button>
          )}
        </div>
      </form>
    </div>
  );
}

/** A labelled form field. */
export function Field({ label, children, hint }: { label: string; children: ReactNode; hint?: string }) {
  return (
    <label className="field">
      <span className="field-label">{label}</span>
      {children}
      {hint && <span className="field-hint">{hint}</span>}
    </label>
  );
}

export interface SwipeAction {
  label: string;
  icon: IconName;
  tone?: 'danger' | 'warning' | 'success' | 'neutral';
  onClick: () => void;
}

/** The row that is slid open, so that opening another one closes it. */
let openSwipeRow: HTMLElement | null = null;

function swipeHome(row: HTMLElement): number {
  return row.querySelector<HTMLElement>('.swipe-lead')?.offsetWidth ?? 0;
}

function closeSwipeRow(row: HTMLElement) {
  row.scrollTo({ left: swipeHome(row), behavior: 'smooth' });
  if (openSwipeRow === row) openSwipeRow = null;
}

/**
 * A list row with iOS swipe actions: `leading` shows when swiping right,
 * `trailing` when swiping left. It is CSS only (scroll-snap, see phone.css):
 * on desktop the actions are hidden and the row looks like a plain card.
 * Every action must also exist in the page (edit sheet, row buttons), so no
 * action is swipe-only. `chevron` adds the "opens a page" arrow on phones.
 */
export function SwipeRow({
  className = '',
  leading = [],
  trailing = [],
  chevron = false,
  testId,
  rowProps,
  children,
}: {
  className?: string;
  leading?: SwipeAction[];
  trailing?: SwipeAction[];
  chevron?: boolean;
  testId?: string;
  /** Extra props of the row, for example the drop target of a reorder. */
  rowProps?: HTMLAttributes<HTMLLIElement>;
  children: ReactNode;
}) {
  const row = useRef<HTMLLIElement>(null);

  // Start with the leading actions out of view, the row itself in view.
  useLayoutEffect(() => {
    if (row.current) row.current.scrollLeft = swipeHome(row.current);
  }, [leading.length]);

  const onScroll = () => {
    const element = row.current;
    if (!element) return;
    if (Math.abs(element.scrollLeft - swipeHome(element)) < 8) {
      if (openSwipeRow === element) openSwipeRow = null;
      return;
    }
    if (openSwipeRow && openSwipeRow !== element) closeSwipeRow(openSwipeRow);
    openSwipeRow = element;
  };

  const actions = (list: SwipeAction[], side: 'lead' | 'trail') => (
    <div className={`swipe-${side}`}>
      {list.map((action) => (
        <button
          key={action.label}
          type="button"
          className={`swipe-action ${action.tone ?? 'neutral'}`}
          onClick={() => {
            if (row.current) closeSwipeRow(row.current);
            action.onClick();
          }}
        >
          <Icon name={action.icon} size={22} />
          <span>{action.label}</span>
        </button>
      ))}
    </div>
  );

  return (
    <li ref={row} className={`card swipe-row ${className}`} data-testid={testId} onScroll={onScroll} {...rowProps}>
      {leading.length > 0 && actions(leading, 'lead')}
      <div className="row-card swipe-content">
        {children}
        {chevron && (
          <span className="chevron" aria-hidden="true">
            <Icon name="chevron" size={18} />
          </span>
        )}
      </div>
      {trailing.length > 0 && actions(trailing, 'trail')}
    </li>
  );
}
