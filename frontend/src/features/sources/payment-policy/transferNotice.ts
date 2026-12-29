export const minutesToken = '{minutes}'

export function validUSDTTransferNotice(template: string): boolean {
  const text = template.trim()
  return Array.from(text).length <= 200 && !/[{}\r\n]/.test(text.split(minutesToken).join('')) && !text.includes('\0')
}

// Keep the text literal: neither Markdown nor vue-i18n should interpret a merchant's copy.
export function formatUSDTTransferNotice(template: string | undefined, minutes: number): string {
  if (typeof template !== 'string' || !validUSDTTransferNotice(template)) return ''
  return template.trim().split(minutesToken).join(String(minutes))
}
