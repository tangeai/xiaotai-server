import type { RecognitionInputProps } from './recognition-input';

export function RecognitionFilterInput({ label, value, options, change }: RecognitionInputProps) {
  return <label className='rec-field'><span className='label'>{label}</span>
    {options ? <select className='rec-input' value={value} onChange={e => change(e.currentTarget.value)}>
      {options.map((name, index) => <option key={index} value={index}>{name}</option>)}
    </select> : <input className='rec-input' type='date' value={value} onChange={e => change(e.currentTarget.value)} />}
  </label>;
}
