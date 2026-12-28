import type { SpeechSliderProps } from './speech-slider';

// The native range owns pointer capture, cancellation and keyboard stepping.
// Only input events change the draft, never the click synthesized after a drag.
export function SpeechSlider({ label, valueText, index, disabled, select }: SpeechSliderProps) {
  return <input className='role-speech-slider' type='range' min={0} max={2} step={1}
    value={index} disabled={disabled} aria-label={label} aria-valuetext={valueText}
    onInput={event => select(event.currentTarget.valueAsNumber)} />;
}
