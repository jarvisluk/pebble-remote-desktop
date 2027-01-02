import test from 'node:test';
import assert from 'node:assert/strict';
import { TerminalWriteBatcher, decodeBase64Bytes } from './terminalWriteBatcher.ts';

function createFakeScheduler() {
  let nextId = 1;
  const tasks = new Map();
  return {
    schedule(cb) {
      const id = nextId++;
      tasks.set(id, cb);
      return id;
    },
    cancel(id) {
      tasks.delete(id);
    },
    get count() {
      return tasks.size;
    },
    flush() {
      const callbacks = [...tasks.values()];
      tasks.clear();
      for (const cb of callbacks) cb();
    },
  };
}

test('decodeBase64Bytes handles empty and valid base64 payloads', () => {
  assert.equal(decodeBase64Bytes('').byteLength, 0);
  const decoded = decodeBase64Bytes(Buffer.from('hello terminal').toString('base64'));
  assert.equal(Buffer.from(decoded).toString('utf8'), 'hello terminal');
});

test('TerminalWriteBatcher coalesces multiple chunks into one scheduled write', () => {
  const writes = [];
  const scheduler = createFakeScheduler();
  const batcher = new TerminalWriteBatcher((chunk) => writes.push(chunk), { scheduler });

  batcher.enqueue(new Uint8Array(0));
  assert.equal(batcher.pendingBytes, 0);
  assert.equal(batcher.pendingChunks, 0);
  assert.equal(scheduler.count, 0);

  batcher.enqueue(new Uint8Array([1, 2, 3]));
  batcher.enqueue(new Uint8Array([4, 5]));
  batcher.enqueue(new Uint8Array([6]));

  assert.equal(batcher.pendingChunks, 3);
  assert.equal(batcher.pendingBytes, 6);
  assert.equal(scheduler.count, 1);
  assert.equal(writes.length, 0);

  scheduler.flush();
  assert.equal(writes.length, 1);
  assert.deepEqual([...writes[0]], [1, 2, 3, 4, 5, 6]);
  assert.equal(batcher.pendingBytes, 0);
  assert.equal(batcher.pendingChunks, 0);
  assert.equal(scheduler.count, 0);
});

test('TerminalWriteBatcher passes single chunk through without copying', () => {
  const writes = [];
  const scheduler = createFakeScheduler();
  const batcher = new TerminalWriteBatcher((chunk) => writes.push(chunk), { scheduler });
  const single = new Uint8Array([10, 20, 30]);

  batcher.enqueue(single);
  batcher.flushNow();

  assert.equal(writes.length, 1);
  assert.equal(writes[0], single);
  assert.equal(scheduler.count, 0);
});

test('TerminalWriteBatcher flushes synchronously when queued bytes hit maxBatchBytes', () => {
  const writes = [];
  const scheduler = createFakeScheduler();
  // Minimum clamp is 1024 bytes.
  const batcher = new TerminalWriteBatcher((chunk) => writes.push(chunk), {
    maxBatchBytes: 16,
    scheduler,
  });

  batcher.enqueue(new Uint8Array(600));
  assert.equal(writes.length, 0);
  assert.equal(scheduler.count, 1);

  batcher.enqueue(new Uint8Array(500));
  assert.equal(writes.length, 1);
  assert.equal(writes[0].byteLength, 1100);
  assert.equal(batcher.pendingBytes, 0);
  assert.equal(scheduler.count, 0);
});

test('TerminalWriteBatcher reset and dispose drop pending data and cancel timers', () => {
  const writes = [];
  const scheduler = createFakeScheduler();
  const batcher = new TerminalWriteBatcher((chunk) => writes.push(chunk), { scheduler });

  batcher.enqueue(new Uint8Array([1, 2]));
  assert.equal(scheduler.count, 1);
  batcher.reset();
  assert.equal(batcher.pendingBytes, 0);
  assert.equal(batcher.pendingChunks, 0);
  assert.equal(scheduler.count, 0);
  batcher.flushNow();
  assert.equal(writes.length, 0);

  // Batcher remains usable after reset.
  batcher.enqueue(new Uint8Array([3, 4]));
  assert.equal(scheduler.count, 1);

  // Dispose cancels scheduled flush and ignores future enqueues.
  batcher.dispose();
  assert.equal(batcher.pendingBytes, 0);
  assert.equal(scheduler.count, 0);
  batcher.enqueue(new Uint8Array([5, 6]));
  assert.equal(batcher.pendingBytes, 0);
  assert.equal(scheduler.count, 0);
  batcher.flushNow();
  assert.equal(writes.length, 0);
});
