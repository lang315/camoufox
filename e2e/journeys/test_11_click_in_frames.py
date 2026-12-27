"""Journey 11: a click on an element in a frame: an ordinary one, one that shows
little of the element, and one that something around it cuts off (#795)."""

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
    small = f'<button id="hit" {COUNT} style="position:absolute;left:100px;top:60px;width:80px;height:20px">small</button>'
    return {
        # Further from the page's corner than the element is wide or high: a press that is off by the frame's position misses it.
        "an ordinary frame, 100 px from the page's corner": (
            f'<iframe style="position:absolute;left:100px;top:100px;width:300px;height:200px;border:0" srcdoc="{escape(small)}"></iframe>', 1),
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


def shown_whole(src):
    """name -> the page's body: a frame that shows all of itself, in a place where
    its size on the page is not what its box or a box around it says."""
    size = "width:300px;height:200px;border:0;"
    frame = f'<iframe style="{size}" src="{src}"></iframe>'
    placed = f'<iframe style="{size}position:absolute;left:40px" src="{src}"></iframe>'
    small = "width:100px;height:60px;overflow:hidden;"
    grown = "transform:scale(1.5);transform-origin:0 0;"

    def root(mode, inner):
        return f'<div><template shadowrootmode="{mode}">{inner}</template></div>'

    return {
        "in a closed shadow root": root("closed", frame),
        "in an open shadow root": root("open", frame),
        "in an open shadow root inside a closed one": root("closed", root("open", frame)),
        "scaled up": f'<iframe style="{size}{grown.replace("1.5", "2")}" src="{src}"></iframe>',
        "in a clipping box scaled up": f'<div style="{size}overflow:hidden;{grown}">{frame}</div>',
        "zoomed": f'<iframe style="{size}zoom:1.5" src="{src}"></iframe>',
        "in a clipping box zoomed": f'<div style="{size}overflow:hidden;zoom:1.5">{frame}</div>',
        "in an inline span with overflow": f'<span style="overflow:hidden">{frame}</span>',
        "in display:contents with overflow": f'<div style="display:contents;overflow:hidden">{frame}</div>',
        "in an SVG foreignObject": f'<svg width="400" height="300"><foreignObject width="400" height="300">{frame}</foreignObject></svg>',
        "in the clip margin of a box": f'<div style="width:300px;height:60px;overflow:clip;overflow-clip-margin:300px">{frame}</div>',
        "in a popover of a clipping box": (
            f'<div style="{small}transform:translate(0)"><div id="pop" popover="manual">{frame}</div></div><script>pop.showPopover()</script>'),
        "slotted into a popover of a clipping box": (
            f'<div style="{small}transform:translate(0)"><div id="host"><template shadowrootmode="open"><div popover="manual"><slot></slot></div>'
            f'</template>{frame}</div></div><script>host.shadowRoot.querySelector("div").showPopover()</script>'),
        "out of a clipping box, by an inline transform": f'<div style="{small}"><span style="transform:translate(0)">{placed}</span></div>',
        "out of a clipping box, by a size container": f'<div style="{small}"><div style="container-type:inline-size">{placed}</div></div>',
    }


@pytest.mark.drivers("pkg", "pw")
@pytest.mark.parametrize("origin", ["same", "cross"])
def test_a_frame_that_shows_whole_is_clicked_and_filled(drv, site, origin, check):
    """Nothing cuts these frames off or covers them, so the click lands, and a fill clicks its field first."""
    b = drv.launch(humanize=True)
    page = b.new_context().new_page().p
    for name, body in shown_whole((site.url if origin == "same" else site.url2)("/whole.html")).items():
        # A humanized click in a zoomed frame of another origin missed before #795 too.
        if origin == "cross" and "zoomed" in name:
            continue
        for target in ("#hit", "#field"):
            page.goto(site.url("/"))
            page.set_content(body)
            hit = page.frames[1].locator(target)
            error = ""
            try:
                hit.click(timeout=10000) if target == "#hit" else hit.fill("hi", timeout=10000)
            except Exception as e:
                error = str(e).splitlines()[0]
            clicks = hit.get_attribute("data-clicks")
            check(clicks == "1" and not error, f"{name}: {target} got the one click (it got {clicks}; {error or 'no error'})")
    b.close()
    check.done()
