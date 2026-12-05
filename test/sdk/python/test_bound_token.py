"""T-1360: the OpenAI and Anthropic SDKs with a token bound to a client certificate as their API key and the
certificate on the SDK's HTTP client (sprint 8.4).

The certificate, its authority and the token are made by the harness; the scripts hold no secret of their own.
"""

import os
import ssl

import anthropic
import httpx2 as httpx  # the SDKs of the locked set are built on httpx2
import openai
import pytest

from conftest import CANARY_COMPLETION, CANARY_PROMPT

BASE = os.environ["PANDOKOS_BOUND_BASE_URL"]
CA = os.environ["PANDOKOS_BOUND_CA_FILE"]
CERT = (os.environ["PANDOKOS_BOUND_CERT_FILE"], os.environ["PANDOKOS_BOUND_KEY_FILE"])
TOKEN = os.environ["PANDOKOS_BOUND_TOKEN"]
KEY = os.environ["PANDOKOS_KEY"]
MESSAGES = [{"role": "user", "content": CANARY_PROMPT}]


def http(cert=None):
    # The authorities and the client certificate go into one context: the client does not combine verify=<file> with cert=.
    ctx = ssl.create_default_context(cafile=CA)
    if cert:
        ctx.load_cert_chain(certfile=cert[0], keyfile=cert[1])
    return httpx.Client(verify=ctx, timeout=20)


def oai(api_key, cert=None):
    return openai.OpenAI(base_url=f"{BASE}/openai/v1", api_key=api_key, http_client=http(cert), max_retries=0)


def ant(api_key, cert=None):
    return anthropic.Anthropic(base_url=f"{BASE}/anthropic", api_key=api_key, http_client=http(cert), max_retries=0)


def test_t1360_openai_chat_and_stream_with_the_bound_token():
    client = oai(TOKEN, CERT)
    completion = client.chat.completions.create(model="fake-basic", messages=MESSAGES)
    assert completion.choices[0].message.content == CANARY_COMPLETION
    chunks = list(client.chat.completions.create(model="fake-basic", messages=MESSAGES, stream=True))
    assert "".join(c.choices[0].delta.content or "" for c in chunks if c.choices) == CANARY_COMPLETION + " end"


def test_t1360_anthropic_message_with_the_bound_token():
    message = ant(TOKEN, CERT).messages.create(model="fake-basic", max_tokens=16, messages=MESSAGES)
    assert message.content[0].text == CANARY_COMPLETION


def test_t1360_the_token_without_the_certificate_is_an_authentication_error():
    with pytest.raises(openai.AuthenticationError):
        oai(TOKEN).chat.completions.create(model="fake-basic", messages=MESSAGES)
    with pytest.raises(anthropic.AuthenticationError):
        ant(TOKEN).messages.create(model="fake-basic", max_tokens=16, messages=MESSAGES)


def test_t1360_a_key_is_still_a_key():
    for cert in (None, CERT):
        completion = oai(KEY, cert).chat.completions.create(model="fake-basic", messages=MESSAGES)
        assert completion.choices[0].message.content == CANARY_COMPLETION
