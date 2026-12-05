import { useEffect, useState } from 'react';
import { useI18n } from '../../i18n';
import { centsToInput, parseEuros } from '../../lib/format';

/**
 * A text input for an amount in euros, stored in cents. It accepts "12,5" and
 * "12.5". While the text is not a valid amount the field is marked invalid and
 * the value does not change; leaving the field puts the last valid amount back.
 */
export function EuroInput({
  value,
  onChange,
  label,
  className,
}: {
  value: number;
  onChange: (cents: number) => void;
  label: string;
  className?: string;
}) {
  const { locale } = useI18n();
  const [text, setText] = useState(() => centsToInput(value, locale));
  const parsed = parseEuros(text);

  // A change from outside (reload, discard): show the new amount.
  useEffect(() => {
    if (parseEuros(text) !== value) setText(centsToInput(value, locale));
    // Only when the value changes: the text is the user's while typing.
  }, [value, locale]);

  return (
    <input
      className={`euro-input${className ? ` ${className}` : ''}`}
      value={text}
      inputMode="decimal"
      aria-label={label}
      aria-invalid={parsed === undefined}
      onChange={(event) => {
        setText(event.target.value);
        const cents = parseEuros(event.target.value);
        if (cents !== undefined && cents !== value) onChange(cents);
      }}
      onBlur={() => {
        if (parsed === undefined) setText(centsToInput(value, locale));
      }}
    />
  );
}
