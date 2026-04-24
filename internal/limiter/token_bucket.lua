-- KEYS[1]  bucket key  (e.g. "ratelimit:ip:1.2.3.4")
-- ARGV[1]  max_tokens  (integer – bucket capacity / burst limit)
-- ARGV[2]  refill_rate (float   – tokens added per second)
-- ARGV[3]  now_ms      (integer – current Unix time in milliseconds)
-- ARGV[4]  cost        (integer – tokens consumed by this request, normally 1)
--
-- Returns: { allowed(0|1), remaining(integer), retry_after_ms(integer) }

local key         = KEYS[1]
local max_tokens  = tonumber(ARGV[1])
local refill_rate = tonumber(ARGV[2])
local now_ms      = tonumber(ARGV[3])
local cost        = tonumber(ARGV[4])

-- Load current bucket state.
local data        = redis.call('HMGET', key, 'tokens', 'last_refill_ms')
local tokens      = tonumber(data[1])
local last_refill = tonumber(data[2])

-- First-time initialisation: full bucket.
if tokens == nil then
    tokens      = max_tokens
    last_refill = now_ms
end

-- Refill proportionally to elapsed time (capped at max_tokens).
local elapsed_ms = math.max(0, now_ms - last_refill)
tokens = math.min(max_tokens, tokens + (elapsed_ms / 1000.0) * refill_rate)

-- Attempt to consume tokens.
local allowed        = 0
local retry_after_ms = 0

if tokens >= cost then
    tokens  = tokens - cost
    allowed = 1
else
    -- How long until the bucket accumulates enough tokens.
    local deficit    = cost - tokens
    retry_after_ms   = math.ceil((deficit / refill_rate) * 1000)
end

-- Persist with a TTL long enough to cover a full refill cycle plus a buffer.
local ttl = math.max(10, math.ceil(max_tokens / refill_rate) + 5)
redis.call('HMSET', key, 'tokens', tokens, 'last_refill_ms', now_ms)
redis.call('EXPIRE', key, ttl)

return {allowed, math.floor(tokens), retry_after_ms}
