"""Divides a long text into the parts that the model reads one at a time."""


def parts(text, size, overlap):
    """(start, end) of the parts of text: at most size characters each, two that follow sharing overlap of them.

    A part ends on white space when there is some in its second half. overlap is less than half of size, so that
    each part goes further than the one before.
    """
    out, start = [], 0
    while len(text) - start > size:
        end = start + size
        for i in range(end - 1, start + size // 2 - 1, -1):
            if text[i].isspace():
                end = i
                break
        out.append((start, end))
        start = end - overlap
    out.append((start, len(text)))
    return out


def fit(text, first, last, overlap, limit, encode):
    """Yields (start, end, encoded) for parts of text[first:last] that each have at most limit tokens.

    encode(string) gives an object whose ids are its tokens. The part itself when it fits; otherwise parts of fewer
    characters, one after the other, that leave no character out and share overlap of them, or a fifth of the one
    before when that one is short. Each starts further than the one before, so the division ends: a single
    character is a part whatever it costs.
    """
    start = first
    while True:
        end = last
        while True:
            encoded = encode(text[start:end])
            count = len(encoded.ids)
            if count <= limit or end - start == 1:
                break
            size = min(end - start - 1, (end - start) * limit // count)
            # Too short to look for white space in: parts() would give an empty part.
            end = start + (parts(text[start:end], size, 0)[0][1] if size > 1 else 1)
        yield start, end, encoded
        if end == last:
            return
        start = end - min(overlap, (end - start) // 5)
