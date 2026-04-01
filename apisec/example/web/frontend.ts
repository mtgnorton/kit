import { createCipheriv, createHash, createHmac, randomBytes } from "node:crypto";

type Mode = "sign" | "encrypt";

type SecureRequest = {
  uid: number;
  timestamp: number;
  nonce: string;
  endpoint: string;
  mode: Mode;
  params?: Record<string, string>;
  cipher?: string;
  sign: string;
};

type SignedHTTPRequest = {
  headers: Record<string, string>;
  body: Record<string, string>;
};

type APIResp<T> = {
  code: number;
  msg: string;
  data: T;
};

type Session = {
  uid: number;
  user_secret: string;
  expires_at: number;
  rotate_after: number;
  need_rotate: boolean;
};

const BASE_URL = process.env.DEMO_BASE_URL || "http://127.0.0.1:18080";
const PUBLIC_SECRET = "public-demo-secret";

async function main() {
  console.log("=== APISEC 闭环前端(TypeScript)开始 ===");
  console.log("后端地址:", BASE_URL);

  const defaultSession = await postJSON<Session>("/default/login", { uid: 10001 });
  console.log("1) default/login 成功, uid=", defaultSession.uid);

  const signReq = buildSignedRequest(
    defaultSession.uid,
    defaultSession.user_secret,
    "/default/protected/sign",
    { action: "create_order", order_id: "SO-20260316-1", amount: "88.00" }
  );
  const signResult = await postJSONWithHeaders<Record<string, unknown>>(
    "/default/protected/sign",
    signReq.body,
    signReq.headers
  );
  console.log("2) sign 模式请求成功, params=", signResult.params);

  let replayBlocked = false;
  try {
    await postJSONWithHeaders("/default/protected/sign", signReq.body, signReq.headers);
  } catch (err) {
    replayBlocked = true;
    console.log("3) 重放拦截生效:", toError(err).message);
  }
  assert(replayBlocked, "预期重复提交被拦截");

  const fullSession = await postJSON<Session>("/full/login", { uid: 20001 });
  console.log("4) full/login 成功, uid=", fullSession.uid);

  const encReq = buildEncryptedRequest(
    fullSession.uid,
    fullSession.user_secret,
    "/full/protected/encrypt",
    { trade_no: "T-20260316-1", amount: "999.00", currency: "USD" }
  );
  const encResult = await postJSON<Record<string, unknown>>("/full/protected/encrypt", encReq);
  console.log("5) encrypt 模式请求成功, params=", encResult.params);

  const newSession = await postJSON<Session>("/full/rotate", { uid: 20001 });
  console.log("6) rotate 成功, 新旧 secret 不同=", newSession.user_secret !== fullSession.user_secret);

  const oldSecretReq = buildEncryptedRequest(
    fullSession.uid,
    fullSession.user_secret,
    "/full/protected/encrypt",
    { trade_no: "T-20260316-2", amount: "100.00" }
  );
  const oldSecretResult = await postJSON<Record<string, unknown>>("/full/protected/encrypt", oldSecretReq);
  console.log("7) 旧 secret 宽限验证成功, used_previous_secret=", oldSecretResult.used_previous_secret);

  const publicReq = buildEncryptedRequest(0, PUBLIC_SECRET, "/full/public/encrypt", { ping: "pong" });
  const publicResult = await postJSON<Record<string, unknown>>("/full/public/encrypt", publicReq);
  console.log("8) 公共接口(uid=0)成功, params=", publicResult.params);

  console.log("=== 闭环完成: 登录 -> 签名 -> 加密 -> 防重放 -> 轮换宽限 -> 公共接口 ===");
}

function buildSignedRequest(
  uid: number,
  userSecret: string,
  endpoint: string,
  params: Record<string, string>
): SignedHTTPRequest {
  const req = buildRequest(uid, userSecret, endpoint, params, "sign");
  return {
    headers: {
      "X-ApiSec-Uid": String(req.uid),
      "X-ApiSec-Mode": req.mode,
      "X-ApiSec-Nonce": req.nonce,
      "X-ApiSec-Timestamp": String(req.timestamp),
      "X-ApiSec-Sign": req.sign,
    },
    body: normalizeParams(params),
  };
}

function buildEncryptedRequest(
  uid: number,
  userSecret: string,
  endpoint: string,
  params: Record<string, string>
): SecureRequest {
  return buildRequest(uid, userSecret, endpoint, params, "encrypt");
}

function buildRequest(
  uid: number,
  userSecret: string,
  endpoint: string,
  params: Record<string, string>,
  mode: Mode
): SecureRequest {
  if (uid < 0) throw new Error("uid must be >= 0");
  if (!userSecret) throw new Error("userSecret is required");

  const clean = normalizeParams(params);
  const req: SecureRequest = {
    uid,
    timestamp: Math.floor(Date.now() / 1000),
    nonce: randomBytes(16).toString("hex"),
    endpoint,
    mode,
    sign: "",
  };

  if (mode === "sign") {
    req.params = clean;
  } else {
    req.cipher = encryptParams(req, userSecret, clean);
  }

  req.sign = signHex(userSecret, req, clean);
  return req;
}

function signHex(secret: string, req: SecureRequest, params: Record<string, string>): string {
  const hmac = createHmac("sha256", Buffer.from(secret, "utf-8"));
  hmac.update(signBase(req, params), "utf-8");
  return hmac.digest("hex");
}

function signBase(req: SecureRequest, params: Record<string, string>): string {
  const keys = Object.keys(params)
    .filter((key) => key && params[key])
    .sort();

  const parts: string[] = [
    `uid=${req.uid}`,
    `timestamp=${req.timestamp}`,
    `nonce=${queryEscape(req.nonce)}`,
    `mode=${queryEscape(req.mode)}`,
    `endpoint=${queryEscape(req.endpoint)}`,
  ];

  for (const key of keys) {
    parts.push(`${queryEscape(key)}=${queryEscape(params[key])}`);
  }
  return parts.join("&");
}

function encryptParams(req: SecureRequest, secret: string, params: Record<string, string>): string {
  const key = deriveKey(req.uid, secret);
  const nonce = randomBytes(12);
  const aad = buildAAD(req);
  const cipher = createCipheriv("aes-256-gcm", key, nonce);
  cipher.setAAD(aad);

  const plaintext = Buffer.from(JSON.stringify(params), "utf-8");
  const encrypted = Buffer.concat([cipher.update(plaintext), cipher.final()]);
  const authTag = cipher.getAuthTag();
  return Buffer.concat([nonce, encrypted, authTag]).toString("base64url");
}

function deriveKey(uid: number, secret: string): Buffer {
  return createHash("sha256")
    .update(`${uid}:${secret}`, "utf-8")
    .digest();
}

function buildAAD(req: SecureRequest): Buffer {
  return Buffer.from(`${req.uid}|${req.timestamp}|${req.nonce}|${req.mode}|${req.endpoint}`, "utf-8");
}

function normalizeParams(params: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(params || {})) {
    if (!key || !value) continue;
    out[key] = value;
  }
  return out;
}

function queryEscape(v: string): string {
  return encodeURIComponent(v).replace(/%20/g, "+");
}

async function postJSON<T>(path: string, payload: unknown): Promise<T> {
  return postJSONWithHeaders<T>(path, payload, {});
}

async function postJSONWithHeaders<T>(
  path: string,
  payload: unknown,
  headers: Record<string, string>
): Promise<T> {
  const resp = await fetch(`${BASE_URL}${path}`, {
    method: "POST",
    headers: { "Content-Type": "application/json", ...headers },
    body: JSON.stringify(payload),
  });
  const body = (await resp.json()) as APIResp<T>;
  if (!resp.ok || body.code !== 0) {
    throw new Error(`POST ${path} failed: status=${resp.status}, msg=${body.msg}`);
  }
  return body.data;
}

function assert(cond: unknown, msg: string): asserts cond {
  if (!cond) {
    throw new Error(msg);
  }
}

function toError(err: unknown): Error {
  if (err instanceof Error) return err;
  return new Error(String(err));
}

main().catch((err) => {
  console.error("执行失败:", toError(err).message);
  process.exitCode = 1;
});
