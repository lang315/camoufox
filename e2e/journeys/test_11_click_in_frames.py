"""Journey 11: a click on an element in a frame that shows little of it, or that
something around the frame cuts off (#795)."""

from html import escape

import pytest

from oracle.docs import cite

COUNT = 'onclick="this.dataset.clicks = +(this.dataset.clicks || 0) + 1"'
# What a press past the edge of the frame lands on: it lies where the target would show without that edge.
BEHIND = f'<button id="behind" {COUNT} style="position:absolute;left:0;top:200px;width:500px;height:350px">behind</button>'
TALL = '<iframe style="width:280px;height:800px;border:0;display:block" src="{src}"></iframe>'
CUT = "position:absolute;left:40px;top:40px;width:300px;height:150px;border:0;"


def cases(site):
    """name -> (the page's body, the frames around #hit from the outside in)."""
    same, cross = (TALL.format(src=url("/framed.html")) for url in (site.url, site.url2))
    short = f'<body style="margin:0"><button id="hit" {COUNT} style="width:200px;height:120px;display:block">tall</button>'
    return {
        "a frame shorter than the element": (
            f'<iframe style="position:absolute;left:40px;top:200px;width:300px;height:36px;border:0" srcdoc="{escape(short)}"></iframe>', 1),
        "a tall frame in a short scrolling box": (f'{BEHIND}<div style="{CUT}overflow:auto">{same}</div>', 1),
        "a cross-origin one in a short scrolling box": (f'{BEHIND}<div style="{CUT}overflow:auto">{cross}</div>', 1),
        "a tall frame in a short frame": (
            f'{BEHIND}<iframe style="{CUT}" srcdoc="{escape("<body style=margin:0>" + same)}"></iframe>', 2),
    }


@pytest.mark.drivers("pkg", "pw")  # goapi has no handle on an element in a frame
@pytest.mark.parametrize("humanize", [False, True], ids=["plain", "humanize"])
def test_click_lands_on_the_element_in_the_frame(drv, site, humanize, check):
    print(cite("humanize") if humanize else "")
    b = drv.launch(humanize=humanize)
    page = b.new_context().new_page().p
    for name, (body, depth) in cases(site).items():
        page.goto(site.url("/"))
        page.set_content(body)
        root = page
        for _ in range(depth):
            root = root.frame_locator("iframe")
        hit = root.locator("#hit")
        error = ""
        try:
            hit.click(timeout=10000)
        except Exception as e:
            error = str(e).splitlines()[0]
        clicks = hit.get_attribute("data-clicks")
        behind = page.locator("#behind").get_attribute("data-clicks") if "behind" in body else None
        check((clicks, behind) == ("1", None),
              f"{name}: the element got the one click (its clicks {clicks}, the page behind's {behind}; {error or 'no error'})")
    b.close()
    check.done()


@pytest.mark.drivers("pkg", "pw")
def test_a_field_in_a_covered_frame_is_filled(drv, site, check):
    """The click before a fill is for the focus alone. A cover over the frame
    keeps it out, as one over a field in the page does; the fill still happens."""
    b = drv.launch(humanize=True)
    page = b.new_context().new_page().p
    field = '<input id="name" style="position:absolute;left:20px;top:20px;width:200px;height:30px">'
    for name, body in {
        "in the page": field,
        "in a frame": f'<iframe style="width:300px;height:150px;border:0" srcdoc="{escape(field)}"></iframe>',
    }.items():
        page.goto(site.url("/"))
        page.set_content(f'<body style="margin:0">{body}<div id="cover" {COUNT} style="position:fixed;inset:0"></div>')
        root = page.frame_locator("iframe") if "iframe" in body else page
        error = ""
        try:
            root.locator("#name").fill("hi", timeout=10000)
        except Exception as e:
            error = str(e).splitlines()[0]
        value, cover = root.locator("#name").input_value(), page.locator("#cover").get_attribute("data-clicks")
        check((value, cover) == ("hi", None),
              f"{name}: the covered field is filled, and nothing is clicked (it holds {value!r}, the cover got {cover}; {error or 'no error'})")
    b.close()
    check.done()
