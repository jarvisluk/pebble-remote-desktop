import crypto from 'node:crypto';
import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import { performance } from 'node:perf_hooks';

const WS_GUID = '258EAFA5-E914-47DA-95CA-C5AB0DC85B11';

// Minimal valid 1x1 JPEG for StillJPEG V2 frames and /api/desktop/frame fallback.
const TINY_JPEG = Buffer.from(
  'ffd8ffe000104a46494600010100000100010000ffdb0043000302020302020303030304030304050805050404050a070706080c0a0c0c0b0a0b0b0d0e12100d0e110e0b0b1016101113141515150c0f171816141812141514ffc0000b080001000101011100ffc40014000100000000000000000000000000000009ffc40014100100000000000000000000000000000000ffda0008010100003f00d2cf20ffd9',
  'hex'
);

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.mjs': 'application/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.json': 'application/json; charset=utf-8',
  '.woff2': 'font/woff2',
};

function encodeWsFrame(opcode, payloadBuf) {
  const len = payloadBuf.length;
  let header;
  if (len < 126) {
    header = Buffer.alloc(2);
    header[0] = 0x80 | opcode;
    header[1] = len;
  } else if (len < 65536) {
    header = Buffer.alloc(4);
    header[0] = 0x80 | opcode;
    header[1] = 126;
    header.writeUInt16BE(len, 2);
  } else {
    header = Buffer.alloc(10);
    header[0] = 0x80 | opcode;
    header[1] = 127;
    header.writeBigUInt64BE(BigInt(len), 2);
  }
  return Buffer.concat([header, payloadBuf]);
}

function buildV2StillJpegPacket(width = 1920, height = 1080) {
  const hdr = Buffer.alloc(32);
  hdr[0] = 2; // version
  hdr[1] = 3; // MSG_STILL_JPEG
  hdr[2] = 0; // codec
  hdr[3] = 0; // flags
  hdr.writeUInt32BE(1, 4); // streamEpoch
  hdr.writeBigUInt64BE(1000n, 8); // ptsUs
  hdr.writeUInt32BE(1, 16); // seq
  hdr.writeUInt16BE(width, 20);
  hdr.writeUInt16BE(height, 22);
  hdr.writeUInt16BE(width, 24);
  hdr.writeUInt16BE(height, 26);
  hdr.writeInt16BE(0, 28);
  hdr.writeInt16BE(0, 30);
  return Buffer.concat([hdr, TINY_JPEG]);
}

function attachWsDecoder(socket, onMessage) {
  let buf = Buffer.alloc(0);
  socket.on('data', (chunk) => {
    buf = Buffer.concat([buf, chunk]);
    while (buf.length >= 2) {
      const b0 = buf[0];
      const b1 = buf[1];
      const opcode = b0 & 0x0f;
      const masked = (b1 & 0x80) !== 0;
      let len = b1 & 0x7f;
      let offset = 2;
      if (len === 126) {
        if (buf.length < 4) return;
        len = buf.readUInt16BE(2);
        offset = 4;
      } else if (len === 127) {
        if (buf.length < 10) return;
        len = Number(buf.readBigUInt64BE(2));
        offset = 10;
      }
      const maskLen = masked ? 4 : 0;
      if (buf.length < offset + maskLen + len) return;
      const mask = masked ? buf.subarray(offset, offset + 4) : null;
      const payload = Buffer.from(buf.subarray(offset + maskLen, offset + maskLen + len));
      buf = buf.subarray(offset + maskLen + len);
      if (mask) {
        for (let i = 0; i < payload.length; i += 1) {
          payload[i] ^= mask[i & 3];
        }
      }
      if (opcode === 0x08) {
        socket.end();
        return;
      }
      if (opcode === 0x09) {
        socket.write(encodeWsFrame(0x0a, payload));
        continue;
      }
      if (opcode === 0x01) {
        onMessage(payload.toString('utf8'));
      }
    }
  });
}

export async function startMockV2Server(distDir) {
  const events = [];
  const sockets = new Set();
  let controlConnected = false;

  const bootstrapPayload = JSON.stringify({
    info: {
      nodeId: 'local-node',
      name: 'Predator E2E Host',
      os: 'linux',
      arch: 'amd64',
      version: '1.1.26',
    },
    capabilities: {
      remoteDesktop: true,
      terminal: true,
      vault: true,
    },
    permissions: {
      screenRecording: true,
      accessibility: true,
    },
    peers: [
      {
        id: 'node-mac-02',
        name: 'Mac Mini E2E',
        os: 'darwin',
        online: true,
        desktopTarget: 'node-mac-02',
      },
    ],
    vaultStatus: { unlocked: true, count: 0 },
    settings: { language: 'en', theme: 'dark' },
  });

  const server = http.createServer((req, res) => {
    const reqUrl = new URL(req.url || '/', 'http://127.0.0.1');
    const pathname = reqUrl.pathname;

    if (pathname === '/api/bootstrap') {
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(bootstrapPayload);
      return;
    }
    if (pathname === '/api/desktop/displays') {
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ displays: [{ id: '0', name: 'Main', width: 1920, height: 1080, primary: true }] }));
      return;
    }
    if (pathname === '/api/desktop/frame') {
      res.writeHead(200, { 'Content-Type': 'image/jpeg' });
      res.end(TINY_JPEG);
      return;
    }
    if (pathname.startsWith('/api/')) {
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end('{}');
      return;
    }

    let filePath = path.join(distDir, pathname === '/' ? 'index.html' : pathname);
    if (!fs.existsSync(filePath) || fs.statSync(filePath).isDirectory()) {
      filePath = path.join(distDir, 'index.html');
    }
    const ext = path.extname(filePath);
    res.writeHead(200, { 'Content-Type': MIME[ext] || 'application/octet-stream' });
    fs.createReadStream(filePath).pipe(res);
  });

  server.on('upgrade', (req, socket) => {
    const key = req.headers['sec-websocket-key'];
    if (!key) {
      socket.destroy();
      return;
    }
    const accept = crypto.createHash('sha1').update(key + WS_GUID).digest('base64');
    socket.write(
      'HTTP/1.1 101 Switching Protocols\r\n' +
        'Upgrade: websocket\r\n' +
        'Connection: Upgrade\r\n' +
        `Sec-WebSocket-Accept: ${accept}\r\n\r\n`
    );
    sockets.add(socket);
    socket.on('close', () => sockets.delete(socket));
    socket.on('error', () => sockets.delete(socket));

    const pathname = new URL(req.url || '/', 'http://127.0.0.1').pathname;
    if (pathname.includes('/ws/desktop/control')) {
      controlConnected = true;
      socket.write(
        encodeWsFrame(0x01, Buffer.from(JSON.stringify({ type: 'hello', role: 'controller', viewOnly: false })))
      );
      attachWsDecoder(socket, (raw) => {
        const ts = performance.now();
        let parsed = null;
        try {
          parsed = JSON.parse(raw);
        } catch {
          parsed = null;
        }
        events.push({ ts, raw, parsed });
        if (parsed && typeof parsed.id === 'number') {
          socket.write(
            encodeWsFrame(0x01, Buffer.from(`{"type":"input_ack","ackId":${parsed.id}}`))
          );
        }
      });
    } else if (pathname.includes('/ws/desktop/v2')) {
      attachWsDecoder(socket, () => {});
      socket.write(encodeWsFrame(0x02, buildV2StillJpegPacket(1920, 1080)));
    } else {
      attachWsDecoder(socket, () => {});
    }
  });

  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const { port } = server.address();
  return {
    url: `http://127.0.0.1:${port}`,
    isControlConnected: () => controlConnected,
    getEvents: () => events.slice(),
    resetEvents: () => {
      events.length = 0;
    },
    close: async () => {
      for (const s of sockets) s.destroy();
      await new Promise((resolve) => server.close(resolve));
    },
  };
}
