import json
from urllib.parse import urlencode
from urllib.request import urlopen


def query(rpc, h):
    params = urlencode(dict(
        path='"/cosmos.bank.v1beta1.Query/Params"',
        height=h,
        prove='false'
    ))

    with urlopen(rpc + '/abci_query?' + params, timeout=5) as f:
        d = json.load(f)

    if d.get('error'):
        raise RuntimeError(d['error'])

    r = d['result']['response']

    # 查询成功，检查返回的高度是否正确
    if int(r['code']) == 0:
        v = int(r['height'])

        if v <= 0 or (h and v != h):
            raise RuntimeError(f'height mismatch: {h} -> {v}')

        return v

    msg = r.get('log', '')

    # 明确的历史版本不可用错误
    if (h and f'failed to load state at height {h};' in msg and
            ('version does not exist' in msg or
             'no commit info found' in msg)):
        return 0

    # 其他错误不能直接当成已修剪
    raise RuntimeError(msg or r['code'])


print('RPC latest first_est count_est')

for line in open('nodes.txt'):
    rpc = line.strip().rstrip('/')

    if not rpc or rpc.startswith('#'):
        continue

    try:
        # height=0 表示最新应用状态
        tip = hi = query(rpc, 0)
        lo = 1

        # 二分查找最早可查询高度
        while lo < hi:
            mid = (lo + hi) // 2

            if query(rpc, mid):
                hi = mid
            else:
                lo = mid + 1

        # 再次验证边界，防止查询期间发生修剪
        if not query(rpc, hi) or (hi > 1 and query(rpc, hi - 1)):
            raise RuntimeError('boundary changed; retry')

        print(rpc, tip, hi, tip - hi + 1)

    except Exception as e:
        print(rpc, 'UNKNOWN', e)