package shared

import "strings"

// throwaway inbox providers (PRD 34.4.7): the commonest ones; a sign-up from these is refused.
// The list is short on purpose: it stops casual abuse, not a determined spammer (codes and rate
// limits do the rest).
var disposableDomains = map[string]bool{}

func init() {
	for _, d := range strings.Fields(`
		10minutemail.com 10minutemail.net 20minutemail.com 33mail.com anonaddy.me burnermail.io
		discard.email dispostable.com emailondeck.com fakeinbox.com fakemail.net getairmail.com
		getnada.com guerrillamail.biz guerrillamail.com guerrillamail.de guerrillamail.info
		guerrillamail.net guerrillamail.org guerrillamailblock.com harakirimail.com inboxbear.com
		incognitomail.org jetable.org mail.tm mail-temp.com maildrop.cc mailcatch.com mailinator.com
		mailinator.net mailnesia.com mailpoof.com mailsac.com mintemail.com moakt.com mohmal.com
		mytemp.email mytrashmail.com nada.email sharklasers.com spam4.me spamgourmet.com
		temp-mail.io temp-mail.org tempail.com tempinbox.com tempmail.dev tempmail.net
		tempmail.plus tempmailo.com tempr.email throwawaymail.com tmail.ws tmpmail.net tmpmail.org
		trashmail.com trashmail.de trashmail.net yopmail.com yopmail.fr yopmail.net emailfake.com
		fexpost.com fextemp.com linshiyouxiang.net grr.la pokemail.net spambox.us mailnull.com`) {
		disposableDomains[d] = true
	}
}

func disposable(email string) bool {
	domain := email[strings.LastIndex(email, "@")+1:]
	for {
		if disposableDomains[domain] {
			return true
		}
		i := strings.Index(domain, ".")
		if i < 0 || !strings.Contains(domain[i+1:], ".") {
			return false
		}
		domain = domain[i+1:]
	}
}
