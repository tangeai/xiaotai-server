import { Picker, Text, View } from '@tarojs/components';

export type RecognitionInputProps = { label: string; value: string; options?: string[]; change(value: string): void };

export function RecognitionFilterInput({ label, value, options, change }: RecognitionInputProps) {
  const item = <View className='rec-input row between'><Text className='grow'>{options ? options[Number(value)] : value || label}</Text><Text>⌄</Text></View>;
  return <View className='rec-field'><Text className='label'>{label}</Text>
    {options ? <Picker mode='selector' range={options} value={Number(value)} onChange={e => change(String(e.detail.value))}>{item}</Picker>
      : <Picker mode='date' value={value} onChange={e => change(e.detail.value)}>{item}</Picker>}
  </View>;
}
