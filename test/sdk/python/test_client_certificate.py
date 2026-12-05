"""T-1325: the OpenAI and Anthropic SDKs with a client certificate on the connection and the literal
client-certificate as their API key (sprint 8.3, section 5.10).

The certificate and the authorities are files the harness makes; the scripts hold no secret of their own.
"""

import os
import ssl

import anthropic
import httpx2 as httpx  # the SDKs of the locked set are built on httpx2
import openai
import pytest

from conftest import CANARY_COMPLETION, CANARY_PROMPT

BASE = os.environ["PANDOKOS_MTLS_BASE_URL"]
CA = os.environ["PANDOKOS_MTLS_CA_FILE"]
CERT = (os.environ["PANDOKOS_MTLS_CERT_FILE"], os.environ["PANDOKOS_MTLS_KEY_FILE"])
STRANGER = (os.environ["PANDOKOS_MTLS_STRANGER_CERT_FILE"], os.environ["PANDOKOS_MTLS_STRANGER_KEY_FILE"])
KEY = os.environ["PANDOKOS_KEY"]
LITERAL = "client-certificate"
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


def test_t1325_openai_chat_and_stream_with_the_certificate():
    client = oai(LITERAL, CERT)
    completion = client.chat.completions.create(model="fake-basic", messages=MESSAGES)
    assert completion.choices[0].message.content == CANARY_COMPLETION
    chunks = list(client.chat.completions.create(model="fake-basic", messages=MESSAGES, stream=True))
    assert "".join(c.choices[0].delta.content or "" for c in chunks if c.choices) == CANARY_COMPLETION + " end"


def test_t1325_anthropic_message_with_the_certificate():
    # The Anthropic SDK sends the key as X-Api-Key; the literal there is the certificate's placeholder too.
    message = ant(LITERAL, CERT).messages.create(model="fake-basic", max_tokens=16, messages=MESSAGES)
    assert message.content[0].text == CANARY_COMPLETION


def test_t1325_a_key_is_still_a_key():
    for cert in (None, CERT):
        completion = oai(KEY, cert).chat.completions.create(model="fake-basic", messages=MESSAGES)
        assert completion.choices[0].message.content == CANARY_COMPLETION


def test_t1325_a_wrong_key_is_refused_with_a_good_certificate():
    with pytest.raises(openai.AuthenticationError):
        oai("pdk_wrong", CERT).chat.completions.create(model="fake-basic", messages=MESSAGES)


def test_t1325_the_literal_without_a_certificate_is_refused():
    with pytest.raises(openai.AuthenticationError):
        oai(LITERAL).chat.completions.create(model="fake-basic", messages=MESSAGES)
    with pytest.raises(anthropic.AuthenticationError):
        ant(LITERAL).messages.create(model="fake-basic", max_tokens=16, messages=MESSAGES)


def test_t1325_a_certificate_of_an_unknown_authority_fails_the_handshake():
    with pytest.raises(openai.APIConnectionError):
        oai(LITERAL, STRANGER).chat.completions.create(model="fake-basic", messages=MESSAGES)
