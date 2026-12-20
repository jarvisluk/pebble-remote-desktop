import test from 'node:test';
import assert from 'node:assert/strict';
import {
  isImeComposingKeyEvent,
  resolveCompositionEndCommitText,
  resolveImeInputCommitText,
} from './desktopImeCore.ts';

test('isImeComposingKeyEvent blocks raw keystrokes during active composition', () => {
  assert.equal(isImeComposingKeyEvent(true, { key: 'a', keyCode: 65, isComposing: false }), true);
  assert.equal(isImeComposingKeyEvent(false, { key: 'a', keyCode: 65, isComposing: true }), true);
  assert.equal(isImeComposingKeyEvent(false, { key: 'Process', keyCode: 65, isComposing: false }), true);
  assert.equal(isImeComposingKeyEvent(false, { key: 'Enter', keyCode: 229, isComposing: false }), true);
  assert.equal(isImeComposingKeyEvent(false, { key: 'a', keyCode: 65, isComposing: false }), false);
  assert.equal(isImeComposingKeyEvent(false, { key: 'Enter', keyCode: 13, isComposing: false }), false);
});

test('resolveCompositionEndCommitText forwards committed CJK text unless read-only or empty', () => {
  assert.equal(resolveCompositionEndCommitText({ readOnly: false, data: '你好世界' }), '你好世界');
  assert.equal(resolveCompositionEndCommitText({ readOnly: false, data: '' }), null);
  assert.equal(resolveCompositionEndCommitText({ readOnly: false, data: undefined }), null);
  assert.equal(resolveCompositionEndCommitText({ readOnly: true, data: '你好' }), null);
});

test('resolveImeInputCommitText forwards only insertText/insertFromComposition when not composing', () => {
  assert.equal(
    resolveImeInputCommitText({ readOnly: false, composing: false, value: '中文', inputType: 'insertFromComposition' }),
    '中文'
  );
  assert.equal(
    resolveImeInputCommitText({ readOnly: false, composing: false, value: 'a', inputType: 'insertText' }),
    'a'
  );
  // Active composition must not leak partial pinyin buffer
  assert.equal(
    resolveImeInputCommitText({ readOnly: false, composing: true, value: 'nihao', inputType: 'insertCompositionText' }),
    null
  );
  assert.equal(
    resolveImeInputCommitText({ readOnly: false, composing: true, value: 'nihao', inputType: 'insertText' }),
    null
  );
  // Non-insert input types and read-only mode are ignored
  assert.equal(
    resolveImeInputCommitText({ readOnly: false, composing: false, value: 'x', inputType: 'deleteContentBackward' }),
    null
  );
  assert.equal(
    resolveImeInputCommitText({ readOnly: true, composing: false, value: '中文', inputType: 'insertFromComposition' }),
    null
  );
  assert.equal(
    resolveImeInputCommitText({ readOnly: false, composing: false, value: '', inputType: 'insertText' }),
    null
  );
});
