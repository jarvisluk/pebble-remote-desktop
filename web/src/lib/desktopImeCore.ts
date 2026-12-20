export interface ImeKeyEventLike {
  isComposing?: boolean;
  key?: string;
  keyCode?: number;
}

export function isImeComposingKeyEvent(composing: boolean, e: ImeKeyEventLike): boolean {
  return composing || Boolean(e.isComposing) || e.key === 'Process' || e.keyCode === 229;
}

export function resolveCompositionEndCommitText(opts: {
  readOnly: boolean;
  data?: string | null;
}): string | null {
  if (opts.readOnly || !opts.data) return null;
  return opts.data;
}

export function resolveImeInputCommitText(opts: {
  readOnly: boolean;
  composing: boolean;
  value: string;
  inputType?: string | null;
}): string | null {
  if (opts.readOnly || opts.composing || !opts.value) return null;
  if (opts.inputType === 'insertText' || opts.inputType === 'insertFromComposition') {
    return opts.value;
  }
  return null;
}
