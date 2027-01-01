// The PDF tickets and documents of a trip.
import { useRef, useState } from 'react';
import { useI18n } from '../../i18n';
import { tripsApi } from '../../lib/api';
import type { TripDetail, TripFile, TripOption } from '../../lib/types';
import { useFeedback } from '../../components/Feedback';
import { Field, Modal } from '../../components/ui';
import { Icon } from '../../components/Icon';
import type { DayEntry } from './day';
import { placeName } from './model';
import type { TripSend } from './useTrip';

const maxBytes = 10 * 1024 * 1024;
const maxName = 120;

/** What a file is tied to, as the value of the "For" select: "option:<id>", "sight:<id>" or "" (the trip). */
const targetOf = (file: TripFile): string => (file.optionId ? `option:${file.optionId}` : file.sightId ? `sight:${file.sightId}` : '');

function targetIds(target: string): { optionId: string; sightId: string } {
  const [kind, id = ''] = target.split(':');
  return { optionId: kind === 'option' ? id : '', sightId: kind === 'sight' ? id : '' };
}

function sizeLabel(bytes: number, locale: string): string {
  const mega = bytes >= 1_000_000;
  return new Intl.NumberFormat(locale, { style: 'unit', unit: mega ? 'megabyte' : 'kilobyte', maximumFractionDigits: mega ? 1 : 0 }).format(
    mega ? bytes / 1_000_000 : Math.max(1, bytes / 1000),
  );
}

/** The tickets and documents at the top of "Prepare". */
export function TicketsSection({ detail, send }: { detail: TripDetail; send: TripSend }) {
  const { t, locale } = useI18n();
  const [editing, setEditing] = useState<{ file?: TripFile }>();
  const { trip, files } = detail;

  const what = (file: TripFile): string => {
    const option = detail.options.find((item) => item.id === file.optionId);
    if (option?.kind === 'stay') {
      const stop = detail.stops.find((item) => item.id === option.stopId);
      return stop ? t('trips.stayIn', { name: stop.name }) : t('trips.type.stay');
    }
    if (option) return t('trips.fileJourney');
    return detail.sights.find((item) => item.id === file.sightId)?.name ?? t('trips.fileWhole');
  };

  return (
    <div className="card trip-files">
      <div className="trip-line">
        <h2>{t('trips.files')}</h2>
        <button type="button" className="button button-primary" onClick={() => setEditing({})}>
          {t('trips.addFile')}
        </button>
      </div>
      {files.length === 0 && <p className="muted small">{t('trips.noFiles')}</p>}
      <ul>
        {files.map((file) => (
          <li key={file.id}>
            <span className="pdf-mark" aria-hidden="true">
              PDF
            </span>
            <span className="row-text grow-text">
              <strong>{file.name}</strong>
              <span className="muted small">
                {what(file)} · {sizeLabel(file.size, locale)}
              </span>
            </span>
            <button type="button" className="icon-button" aria-label={`${t('common.edit')}: ${file.name}`} title={t('common.edit')} onClick={() => setEditing({ file })}>
              <Icon name="edit" size={18} />
            </button>
            <a className="button" href={tripsApi.fileUrl(trip.id, file.id)} target="_blank" rel="noopener" aria-label={`${t('trips.open')}: ${file.name}`}>
              {t('trips.open')}
            </a>
          </li>
        ))}
      </ul>
      {files.length > 0 && <p className="muted small">{t('trips.filesHint')}</p>}
      {editing && <FileSheet detail={detail} file={editing.file} send={send} onClose={() => setEditing(undefined)} />}
    </div>
  );
}

/** Adds a PDF (without `file`), or renames, moves or deletes one. */
function FileSheet({ detail, file, target: initial = '', send, onClose }: { detail: TripDetail; file?: TripFile; target?: string; send: TripSend; onClose: () => void }) {
  const { t } = useI18n();
  const { showError } = useFeedback();
  const [chosen, setChosen] = useState<File>();
  const [name, setName] = useState(file?.name ?? '');
  const [target, setTarget] = useState(file ? targetOf(file) : initial);
  const [busy, setBusy] = useState(false);
  // A name typed by hand is not replaced by the next chosen file.
  const typed = useRef(false);

  const choose = (input: HTMLInputElement) => {
    const next = input.files?.[0];
    // Refused here too: no need to send 10 MB to learn it.
    const problem = !next
      ? undefined
      : next.size === 0
        ? t('err.empty_file')
        : next.size > maxBytes
          ? t('err.file_too_large')
          : next.type !== 'application/pdf' && !/\.pdf$/i.test(next.name)
            ? t('err.unsupported_file')
            : undefined;
    if (problem) {
      showError(problem);
      input.value = '';
    }
    setChosen(problem ? undefined : next);
    if (next && !problem && !typed.current) setName(next.name.replace(/\.pdf$/i, '').slice(0, maxName));
  };

  const save = async () => {
    setBusy(true);
    const ids = targetIds(target);
    const ok = file
      ? await send('PATCH', `files/${file.id}`, { name: name.trim(), ...ids })
      : await send('POST', `files?${new URLSearchParams({ name: name.trim(), ...ids })}`, chosen);
    setBusy(false);
    if (ok) onClose();
  };

  const remove = () => {
    if (!file || !window.confirm(t('trips.deleteFileConfirm', { name: file.name }))) return;
    void send('DELETE', `files/${file.id}`).then((ok) => ok && onClose());
  };

  const journey = (option: TripOption) => {
    const home = t('trips.home');
    return `${placeName(detail, option.fromStopId, home)} → ${placeName(detail, option.toStopId, home)}, ${option.name}`;
  };
  const groups = [
    {
      label: t('trips.fileStays'),
      items: detail.options
        .filter((option) => option.kind === 'stay')
        .map((option) => ({ value: `option:${option.id}`, label: [option.name, detail.stops.find((stop) => stop.id === option.stopId)?.name].filter(Boolean).join(', ') })),
    },
    {
      label: t('trips.fileJourneys'),
      items: detail.options.filter((option) => option.kind === 'transport').map((option) => ({ value: `option:${option.id}`, label: journey(option) })),
    },
    { label: t('trips.fileSights'), items: detail.sights.map((sight) => ({ value: `sight:${sight.id}`, label: sight.name })) },
  ];

  return (
    <Modal
      className="trip-sheet"
      title={t(file ? 'trips.editFile' : 'trips.addFile')}
      onClose={onClose}
      onSubmit={() => void save()}
      submitLabel={file ? undefined : t('common.add')}
      canSubmit={name.trim() !== '' && (file !== undefined || chosen !== undefined)}
      busy={busy}
      locked={busy}
      footer={
        file && (
          <button type="button" className="button button-danger" onClick={remove}>
            <Icon name="trash" size={18} /> {t('common.delete')}
          </button>
        )
      }
    >
      {!file && (
        <Field label={t('trips.fileField')}>
          {/* The native control is hidden but keeps the focus: the label around it opens the picker. */}
          <span className="file-pick">
            <input className="file-pick-input" type="file" accept="application/pdf,.pdf" onChange={(e) => choose(e.target)} />
            <span className="button">{t('trips.fileChoose')}</span>
            <span className="file-pick-name muted small">{chosen ? chosen.name : t('trips.fileNone')}</span>
          </span>
        </Field>
      )}
      <Field label={t('trips.fileName')}>
        <input
          value={name}
          onChange={(e) => {
            typed.current = e.target.value !== '';
            setName(e.target.value);
          }}
          maxLength={maxName}
        />
      </Field>
      <Field label={t('trips.fileFor')}>
        <select value={target} onChange={(e) => setTarget(e.target.value)}>
          <option value="">{t('trips.fileWhole')}</option>
          {groups.map(
            (group) =>
              group.items.length > 0 && (
                <optgroup key={group.label} label={group.label}>
                  {group.items.map((item) => (
                    <option key={item.value} value={item.value}>
                      {item.label}
                    </option>
                  ))}
                </optgroup>
              ),
          )}
        </select>
      </Field>
      {busy && !file && (
        <p className="field-hint" role="status">
          {t('trips.uploading')}
        </p>
      )}
    </Modal>
  );
}

/** "Ticket": opens the file, or a small menu when there are several. Nothing without a file. */
export function TicketButton({ tripId, files, name }: { tripId: string; files: TripFile[]; name: string }) {
  const { t, tp } = useI18n();
  if (files.length === 0) return null;
  if (files.length === 1) {
    return (
      <a className="button ticket-button" href={tripsApi.fileUrl(tripId, files[0].id)} target="_blank" rel="noopener" aria-label={`${t('trips.ticket')}: ${name}`}>
        {t('trips.ticket')}
      </a>
    );
  }
  return (
    <details
      className="ticket-menu"
      // Closes when the focus leaves it, or with Escape.
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) event.currentTarget.open = false;
      }}
      onKeyDown={(event) => {
        if (event.key === 'Escape') event.currentTarget.open = false;
      }}
    >
      {/* Safari does not focus a summary or a link on click: without it the menu would close first. */}
      <summary className="button ticket-button" tabIndex={0} onClick={(event) => event.currentTarget.focus()}>
        {tp('trips.tickets', files.length)}
      </summary>
      <ul>
        {files.map((file) => (
          <li key={file.id}>
            <a href={tripsApi.fileUrl(tripId, file.id)} target="_blank" rel="noopener" tabIndex={0}>
              {file.name}
            </a>
          </li>
        ))}
      </ul>
    </details>
  );
}

/** The tickets of one line of a day: its sight, its journey or its stay. */
export function EntryTicket({ detail, entry }: { detail: TripDetail; entry: DayEntry }) {
  const option = entry.kind === 'leg' ? entry.option : entry.kind === 'arrival' ? entry.stay : undefined;
  const files =
    entry.kind === 'sight'
      ? detail.files.filter((file) => file.sightId === entry.sight.id)
      : detail.files.filter((file) => option !== undefined && file.optionId === option.id);
  return <TicketButton tripId={detail.trip.id} files={files} name={entry.kind === 'sight' ? entry.sight.name : (option?.name ?? '')} />;
}

/** On an option card: its tickets, and "Add a PDF" once it is booked. */
export function OptionTickets({ detail, option, send }: { detail: TripDetail; option: TripOption; send: TripSend }) {
  const { t } = useI18n();
  const [adding, setAdding] = useState(false);
  const files = detail.files.filter((file) => file.optionId === option.id);
  if (files.length === 0 && option.status !== 'booked') return null;
  return (
    <div className="option-buttons">
      <TicketButton tripId={detail.trip.id} files={files} name={option.name} />
      {option.status === 'booked' && (
        <button type="button" className="trip-link-button" onClick={() => setAdding(true)}>
          <Icon name="plus" size={16} /> {t('trips.addFile')}
        </button>
      )}
      {adding && <FileSheet detail={detail} target={`option:${option.id}`} send={send} onClose={() => setAdding(false)} />}
    </div>
  );
}
