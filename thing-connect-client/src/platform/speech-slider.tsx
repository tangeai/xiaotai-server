import { Slider } from '@tarojs/components';

export interface SpeechSliderProps {
  label: string;
  valueText: string;
  index: number;
  disabled: boolean;
  select: (index: number) => void;
}

export function SpeechSlider({ label, valueText, index, disabled, select }: SpeechSliderProps) {
  return <Slider className='role-speech-slider' min={0} max={2} step={1} value={index}
    disabled={disabled} ariaLabel={label + ' · ' + valueText}
    activeColor={disabled ? '#b8bfbb' : '#07c160'} backgroundColor='#e5e9e7' blockSize={20}
    onChanging={e => select(e.detail.value)} onChange={e => select(e.detail.value)} />;
}
