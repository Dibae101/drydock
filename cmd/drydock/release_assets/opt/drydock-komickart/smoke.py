import http.cookiejar
import json
import os
import subprocess
import urllib.parse
import urllib.request
import uuid

sysname = 'drydock-' + uuid.uuid4().hex
compose = ["docker", "compose", "--project-name", "drydock-komickart", "-f", "/opt/drydock-komickart/compose.yaml"]
def django(program):
    r = subprocess.run(compose + ["exec", "-T", "web", "python", "manage.py", "shell", "-c", program], check=False, capture_output=True, text=True)
    if r.returncode:
        print(r.stderr, flush=True)
        r.check_returncode()
    return r.stdout

base = "http://127.0.0.1:18080"
jar = http.cookiejar.CookieJar()
client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
def fetch(path, form=None):
    request = urllib.request.Request(base + path, data=urllib.parse.urlencode(form).encode() if form else None)
    with client.open(request, timeout=15) as r:
        assert r.status == 200, (path,r.status)
        return r.read(),r.headers
fixture = ''
try:
    setup = f"""
import io,json
from django.core.files.base import ContentFile
from category.models import Category
from store.models import Product
from PIL import Image
tag={sysname!r}
category=Category.objects.create(category_name=tag,slug=tag)
item=Product(product_name=tag,slug=tag,price=12,stock=5,category=category)
out=io.BytesIO()
Image.new("RGB",(8,8),"navy").save(out,"PNG")
item.image.save(tag+".png",ContentFile(out.getvalue()),save=False)
item.save()
print(json.dumps(dict(id=item.pk,path=item.get_url(),image=item.image.url)))
"""
    fixture=json.loads(django(setup).strip().splitlines()[-1])
    detail,_=fetch(fixture["path"])
    assert sysname.encode() in detail, "Product appears in DB but not the rendered product page"
    image,headers=fetch(fixture["image"])
    assert image[:8]==b'\x89PNG\r\n\x1a\n' and headers.get_content_type()=="image/png", "Product image not served as PNG"
    csrf=next(c.value for c in jar if c.name=="csrftoken")
    cart,_=fetch(f"/cart/add_cart/{fixture['id']}/",{"csrfmiddlewaretoken":csrf})
    assert sysname.encode() in cart, "POST did not produce a visible cart item"
    session=next(c.value for c in jar if c.name=="sessionid")
    count=django(f"from carts.models import CartItem; print(CartItem.objects.filter(product__slug={sysname!r}, cart__cart_id={session!r}, quantity=1).count())").strip().splitlines()[-1]
    assert count=="1", "Cart write did not persist in SQLite"
    print("PASS: rendered catalog item, uploaded PNG delivery, CSRF-protected cart POST, SQLite read-back")
finally:
    session=next((c.value for c in jar if c.name=="sessionid"),"")
    print(django(f"""
from category.models import Category
from store.models import Product
from django.core.files.storage import default_storage
from carts.models import Cart
from django.contrib.sessions.models import Session
for product in Product.objects.filter(slug={sysname!r}):
    product.image.delete(save=False)
p='photos/products/'+{sysname!r}+'.png'
if default_storage.exists(p): default_storage.delete(p)
Category.objects.filter(slug={sysname!r},category_name={sysname!r}).delete()
if {session!r}:
    Cart.objects.filter(cart_id={session!r}).delete()
    Session.objects.filter(session_key={session!r}).delete()
assert not Product.objects.filter(slug={sysname!r}).exists()
assert not default_storage.exists(p)
print('Removed test product, image, cart and session')
""").strip().splitlines()[-1])
