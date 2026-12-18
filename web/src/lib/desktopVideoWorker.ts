/**
 * Thin Vite Web Worker entrypoint for off-main-thread Desktop V2/V1 video decoding
 * and OffscreenCanvas rendering.
 */

import {
  createDesktopVideoWorkerHandler,
  type DesktopWorkerScope,
} from './desktopVideoWorkerCore.ts';

createDesktopVideoWorkerHandler(self as unknown as DesktopWorkerScope);
