import test from 'node:test';
import assert from 'node:assert/strict';
import { evaluateSoftKeyboardMetrics, shouldShowTouchAccessoryBar } from './softKeyboard.ts';

test('detects mobile soft keyboard via visualViewport shrink', () => {
  const res = evaluateSoftKeyboardMetrics({
    isCoarsePointer: true,
    pageVisible: true,
    windowFocused: true,
    layoutHeight: 844,
    baselineHeight: 844,
    visualHeight: 508,
    visualOffsetTop: 0,
    wasOpen: false,
  });
  assert.equal(res.open, true);
  assert.equal(res.offsetBottom, 336);
});

test('ignores hardware keyboard shortcut strip, dismissed frames, desktop, and unfocused pages', () => {
  assert.equal(
    evaluateSoftKeyboardMetrics({
      isCoarsePointer: true,
      pageVisible: true,
      windowFocused: true,
      layoutHeight: 834,
      baselineHeight: 834,
      visualHeight: 774,
      visualOffsetTop: 0,
      wasOpen: false,
    }).open,
    false
  );
  assert.equal(
    evaluateSoftKeyboardMetrics({
      isCoarsePointer: false,
      pageVisible: true,
      windowFocused: true,
      layoutHeight: 844,
      baselineHeight: 844,
      visualHeight: 500,
      visualOffsetTop: 0,
      wasOpen: false,
    }).open,
    false
  );
  assert.equal(
    evaluateSoftKeyboardMetrics({
      isCoarsePointer: true,
      pageVisible: false,
      windowFocused: true,
      layoutHeight: 844,
      baselineHeight: 844,
      visualHeight: 500,
      visualOffsetTop: 0,
      wasOpen: true,
    }).open,
    false
  );
});

test('shouldShowTouchAccessoryBar gates on active + focus + soft keyboard', () => {
  assert.equal(
    shouldShowTouchAccessoryBar({
      isCoarsePointer: true,
      isActive: true,
      isReadOnly: false,
      isPageVisible: true,
      isSoftKeyboardOpen: true,
      isInputFocused: true,
    }),
    true
  );
  assert.equal(
    shouldShowTouchAccessoryBar({
      isCoarsePointer: true,
      isActive: true,
      isReadOnly: false,
      isPageVisible: true,
      isSoftKeyboardOpen: false,
      isInputFocused: true,
    }),
    false
  );
  assert.equal(
    shouldShowTouchAccessoryBar({
      isCoarsePointer: true,
      isActive: false,
      isReadOnly: false,
      isPageVisible: true,
      isSoftKeyboardOpen: true,
      isInputFocused: true,
    }),
    false
  );
});
