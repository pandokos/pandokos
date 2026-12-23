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
