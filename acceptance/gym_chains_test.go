package acceptance

import (
	"strings"
	"testing"
)

func chainByName(list Val, name string) (Val, bool) {
	for _, c := range list.Arr() {
		if c.Get("name").Str() == name {
			return c, true
		}
	}
	return Val{}, false
}

func TestChainsAreKeptByStaffAndUsersPickFromThem(t *testing.T) {
	t.Parallel()
	user, mod := newUser(t, "chainuser"), roleUser(t, "chainmod", "moderator")
	name := "Gld" + randLetters(10)

	// Only staff add chains; a second spelling of one is a conflict.
	errBody(t, post(t, "/gym-chains", user.Token, map[string]any{"name": name}), 403, "only moderators can add chains", "forbidden")
	c := created(t, post(t, "/gym-chains", mod.Token, map[string]any{"name": "  " + name + "  "}))
	str(t, "name trimmed", c.Get("name"), name)
	num(t, "no gyms yet", c.Get("gyms"), 0)
	errBody(t, post(t, "/gym-chains", mod.Token, map[string]any{"name": name + " "}), 409, "that chain is already in the list", "chain_exists")
	status(t, post(t, "/gym-chains", mod.Token, map[string]any{"name": " "}), 400)
	unauthorized(t, get(t, "/gym-chains", ""))

	// A user picks from the list (any capitalisation) but cannot invent one.
	g := created(t, createGym(t, user.Token, map[string]any{"name": "Chain Pick " + randLetters(10), "chain": name, "force": true}))
	str(t, "listed chain", g.Get("chain"), name)
	status(t, createGym(t, user.Token, map[string]any{"name": "Chain Invent " + randLetters(10), "chain": "Nope" + randLetters(10), "force": true}), 400)
	gymID := g.Get("id").Str()
	status(t, patch(t, "/gyms/"+gymID, user.Token, map[string]any{"chain": "Nope" + randLetters(10)}), 400)

	// A moderator setting an unlisted chain adds it to the list.
	fresh := "Fresh" + randLetters(10)
	created(t, createGym(t, mod.Token, map[string]any{"name": "Chain Staff " + randLetters(10), "chain": fresh, "force": true}))
	list := ok(t, get(t, "/gym-chains", user.Token)).JSON
	if _, found := chainByName(list, fresh); !found {
		t.Fatalf("%q was not added to the list", fresh)
	}
	gc, _ := chainByName(list, name)
	num(t, "one gym has it", gc.Get("gyms"), 1)

	// The suggestions endpoint the app already used still returns names.
	var names []string
	for _, e := range ok(t, get(t, "/gyms/chains", user.Token)).JSON.Arr() {
		names = append(names, e.Str())
	}
	isTrue(t, "names include both", contains(names, name) && contains(names, fresh))

	// Renaming renames it on every gym; only staff may.
	id := gc.Get("id").Str()
	newName := "Ren" + randLetters(10)
	errBody(t, patch(t, "/gym-chains/"+id, user.Token, map[string]any{"name": newName}), 403, "only moderators can rename chains", "forbidden")
	r := ok(t, patch(t, "/gym-chains/"+id, mod.Token, map[string]any{"name": newName}))
	str(t, "renamed", r.Get("name"), newName)
	str(t, "the gym follows", ok(t, get(t, "/gyms/"+gymID, user.Token)).Get("gym").Get("chain"), newName)

	// Renaming to another chain merges the two.
	freshID := ""
	for _, e := range ok(t, get(t, "/gym-chains", mod.Token)).JSON.Arr() {
		if e.Get("name").Str() == fresh {
			freshID = e.Get("id").Str()
		}
	}
	m := ok(t, patch(t, "/gym-chains/"+id, mod.Token, map[string]any{"name": fresh}))
	eq(t, "the other chain remains", m.Get("id").Str(), freshID)
	num(t, "both gyms now", m.Get("gyms"), 2)
	str(t, "the gym moved", ok(t, get(t, "/gyms/"+gymID, user.Token)).Get("gym").Get("chain"), fresh)
	notFound(t, patch(t, "/gym-chains/"+id, mod.Token, map[string]any{"name": "Gone" + randLetters(8)}))

	// A chain in use cannot be deleted; an unused one can, by staff only.
	errBody(t, del(t, "/gym-chains/"+freshID, mod.Token), 409, "gyms still use this chain: rename it to another chain to merge them", "chain_in_use")
	spare := created(t, post(t, "/gym-chains", mod.Token, map[string]any{"name": "Spare" + randLetters(10)})).Get("id").Str()
	errBody(t, del(t, "/gym-chains/"+spare, user.Token), 403, "only moderators can remove chains", "forbidden")
	noContent(t, del(t, "/gym-chains/"+spare, mod.Token))
	notFound(t, del(t, "/gym-chains/"+spare, mod.Token))
}

func TestChainRequestsAreAskedForByAnyoneAndSettledByStaff(t *testing.T) {
	t.Parallel()
	user, other, mod := newUser(t, "requser"), newUser(t, "reqother"), roleUser(t, "reqmod", "moderator")
	name := "Req" + randLetters(10)

	// Anyone asks; the list of requests is for staff.
	req := created(t, post(t, "/gym-chain-requests", user.Token, map[string]any{"name": "  " + name + " "}))
	str(t, "name trimmed", req.Get("name"), name)
	status(t, post(t, "/gym-chain-requests", user.Token, map[string]any{"name": " "}), 400)
	unauthorized(t, post(t, "/gym-chain-requests", "", map[string]any{"name": name}))
	errBody(t, get(t, "/gym-chain-requests", user.Token), 403, "only moderators can see chain requests", "forbidden")
	errBody(t, post(t, "/gym-chain-requests/"+req.Get("id").Str()+"/approve", user.Token, nil), 403, "only moderators can approve chain requests", "forbidden")

	// The same chain asked for twice is one request; a chain already listed cannot be asked for.
	errBody(t, post(t, "/gym-chain-requests", other.Token, map[string]any{"name": strings.ToUpper(name)}), 409, "someone has asked for that chain already", "chain_requested")
	listed := "Listed" + randLetters(10)
	created(t, post(t, "/gym-chains", mod.Token, map[string]any{"name": listed}))
	errBody(t, post(t, "/gym-chain-requests", user.Token, map[string]any{"name": listed}), 409, "that chain is already in the list", "chain_exists")

	// Staff see who asked, and approving adds the chain.
	found := func(list Val, n string) (Val, bool) {
		for _, r := range list.Arr() {
			if r.Get("name").Str() == n {
				return r, true
			}
		}
		return Val{}, false
	}
	r, okFound := found(ok(t, get(t, "/gym-chain-requests", mod.Token)).JSON, name)
	isTrue(t, "request is listed", okFound)
	str(t, "who asked", r.Get("username"), user.Name)
	c := ok(t, post(t, "/gym-chain-requests/"+req.Get("id").Str()+"/approve", mod.Token, nil))
	str(t, "chain added", c.Get("name"), name)
	_, onList := chainByName(ok(t, get(t, "/gym-chains", user.Token)).JSON, name)
	isTrue(t, "now on the list", onList)
	_, still := found(ok(t, get(t, "/gym-chain-requests", mod.Token)).JSON, name)
	isTrue(t, "request settled", !still)
	status(t, post(t, "/gym-chain-requests/"+req.Get("id").Str()+"/approve", mod.Token, nil), 404)

	// Declining removes it without adding the chain; staff adding a chain directly settles a matching request.
	no := "No" + randLetters(10)
	nr := created(t, post(t, "/gym-chain-requests", user.Token, map[string]any{"name": no}))
	errBody(t, del(t, "/gym-chain-requests/"+nr.Get("id").Str(), user.Token), 403, "only moderators can decline chain requests", "forbidden")
	noContent(t, del(t, "/gym-chain-requests/"+nr.Get("id").Str(), mod.Token))
	_, onList = chainByName(ok(t, get(t, "/gym-chains", user.Token)).JSON, no)
	isTrue(t, "declined chain not added", !onList)
	direct := "Direct" + randLetters(10)
	created(t, post(t, "/gym-chain-requests", user.Token, map[string]any{"name": direct}))
	created(t, post(t, "/gym-chains", mod.Token, map[string]any{"name": direct}))
	_, still = found(ok(t, get(t, "/gym-chain-requests", mod.Token)).JSON, direct)
	isTrue(t, "added directly settles the request", !still)

	// One person may not flood the list.
	flooder := newUser(t, "reqflood")
	for i := 0; i < 5; i++ {
		created(t, post(t, "/gym-chain-requests", flooder.Token, map[string]any{"name": "Flood" + randLetters(12)}))
	}
	errBody(t, post(t, "/gym-chain-requests", flooder.Token, map[string]any{"name": "Flood" + randLetters(12)}), 409, "you have several requests waiting already: a moderator will get to them", "too_many_requests")
}
