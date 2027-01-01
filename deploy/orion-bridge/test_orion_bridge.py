"""python3 -m unittest discover deploy/orion-bridge — без сети и ключей."""
import http.client
import json
import threading
import time
import unittest
from unittest import mock

import orion_bridge as b


def good(name):
    return lambda p, m, t: (name + ":" + p, name)


def bad(p, m, t):
    raise RuntimeError("down")


class Chain(unittest.TestCase):
    def setUp(self):
        b._failed.clear()
        mock.patch("builtins.print").start()
        self.addCleanup(mock.patch.stopall)

    def chain(self, free, router, code):
        mock.patch.dict(b.CHAIN, {"freellmapi": (free, 9), "openrouter": (router, 9), "opencode": (code, 9)}).start()

    def test_next_answers_when_previous_is_down(self):
        self.chain(good("f"), good("r"), good("c"))
        self.assertEqual(b.answer("x")["backend"], "freellmapi")
        self.chain(bad, good("r"), good("c"))
        self.assertEqual(b.answer("x")["backend"], "openrouter")
        self.chain(bad, bad, good("c"))
        self.assertEqual(b.answer("x")["backend"], "opencode")
        self.chain(bad, bad, bad)
        self.assertEqual(b.answer("x")["error"], "all_backends_failed")

    def test_failed_goes_last_then_returns(self):
        self.chain(bad, good("r"), good("c"))
        b.answer("x")
        self.assertEqual(b.order("")[-1], "freellmapi")
        b._failed["freellmapi"] -= b.PAUSE
        self.assertEqual(b.order("")[0], "freellmapi")

    def test_chosen_opencode_model_goes_first(self):
        self.assertEqual(b.order("opencode/x-free")[0], "opencode")

    def test_http(self):
        def slow(p, m, t):
            time.sleep(0.5)
            return p, "slow"
        self.chain(slow, bad, bad)
        srv = b.ThreadingHTTPServer(("127.0.0.1", 0), b.Handler)
        threading.Thread(target=srv.serve_forever, daemon=True).start()
        self.addCleanup(srv.server_close)
        self.addCleanup(srv.shutdown)

        def post(body, **headers):
            c = http.client.HTTPConnection("127.0.0.1", srv.server_port, timeout=5)
            c.request("POST", "/chat", body, {"Content-Type": "application/json", **headers})
            r = c.getresponse()
            out = r.status, json.loads(r.read())
            c.close()
            return out
        ok = json.dumps({"prompt": "привет"})
        self.assertEqual(post(ok)[1]["reply"], "привет")
        self.assertEqual(post(ok, **{"Content-Type": "text/plain"})[0], 415)
        self.assertEqual(post(ok, Host="evil.example")[0], 404)
        self.assertEqual(post("[]")[0], 400)
        start, got = time.monotonic(), []
        ts = [threading.Thread(target=lambda: got.append(post(ok)[0])) for _ in range(4)]
        [t.start() for t in ts]
        [t.join() for t in ts]
        self.assertEqual(got, [200] * 4)
        self.assertLess(time.monotonic() - start, 1.5)   # не по очереди


if __name__ == "__main__":
    unittest.main()
