export interface ClipboardPort {
  writeText(text: string): Promise<void>
}

export interface SharedDevicePorts {
  clipboard: ClipboardPort
}
