"""The engines behind the contract. An engine has a `name` and one method:

    find(text, rules, country, spans) -> [(start, end, rule)], spans

`rules` are those of the kinds asked, `country` is None or one of the modules', `spans` is what the model said, which an
engine gives back as it is or changed. What an engine cannot do is an exception, never an empty answer.
"""


def build(name, modules):
    if name == "presidio":
        from engines.presidio import Engine
    elif name == "plain":
        from engines.plain import Engine
    else:
        from engines.lean import Engine
    return Engine(modules)
