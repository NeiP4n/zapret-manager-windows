package zapret

// Blob registry of Zapret2 - the blob sections of the router's
// /etc/config/zapret2 (StressOzz v5.100, files/Zapret2/zapret2), in file
// order: name, file in files/fake, enabled by default there. Strategies
// reference blobs by name (blob=<name>, pattern=<name>); winws2 gets the
// file through a --blob=<name>:@<path> definition at startup.
type blobDef struct {
	Name string
	File string
	On   bool
}

var blobRegistry = []blobDef{
	{"blob_dht_find_node", "dht_find_node.bin", false},
	{"blob_dht_get_peers", "dht_get_peers.bin", false},
	{"blob_discord_ip_discovery_with_port", "discord-ip-discovery-with-port.bin", false},
	{"blob_discord_ip_discovery_without_port", "discord-ip-discovery-without-port.bin", false},
	{"blob_dtls_clienthello_w3_org", "dtls_clienthello_w3_org.bin", false},
	{"blob_http_iana_org", "http_iana_org.bin", false},
	{"blob_isakmp_initiator_request", "isakmp_initiator_request.bin", false},
	{"blob_quic_3", "quic_3.bin", false},
	{"blob_quic_4", "quic_4.bin", false},
	{"blob_quic_initial_facebook_com", "quic_initial_facebook_com.bin", false},
	{"blob_quic_initial_facebook_com_quiche", "quic_initial_facebook_com_quiche.bin", false},
	{"blob_quic_initial_rr1___sn_xguxaxjvh_n8me_googlevideo_com_kyber_1", "quic_initial_rr1---sn-xguxaxjvh-n8me_googlevideo_com_kyber_1.bin", false},
	{"blob_quic_initial_rr1___sn_xguxaxjvh_n8me_googlevideo_com_kyber_2", "quic_initial_rr1---sn-xguxaxjvh-n8me_googlevideo_com_kyber_2.bin", false},
	{"blob_quic_initial_rr2___sn_gvnuxaxjvh_o8ge_googlevideo_com", "quic_initial_rr2---sn-gvnuxaxjvh-o8ge_googlevideo_com.bin", false},
	{"blob_quic_initial_rutracker_org", "quic_initial_rutracker_org.bin", false},
	{"blob_quic_initial_rutracker_org_kyber_1", "quic_initial_rutracker_org_kyber_1.bin", false},
	{"blob_quic_initial_rutracker_org_kyber_2", "quic_initial_rutracker_org_kyber_2.bin", false},
	{"blob_quic_initial_vk_com", "quic_initial_vk_com.bin", false},
	{"blob_quic_initial_www_google_com", "quic_initial_www_google_com.bin", false},
	{"blob_quic_short_header", "quic_short_header.bin", false},
	{"blob_rdp", "rdp.bin", false},
	{"blob_sip", "sip.bin", false},
	{"blob_stun", "stun.bin", true},
	{"blob_tls_clienthello_escapefromtarkov_com", "tls_clienthello_escapefromtarkov_com.bin", false},
	{"blob_tls_clienthello_gosuslugi_ru", "tls_clienthello_gosuslugi_ru.bin", true},
	{"blob_tls_clienthello_iana_org", "tls_clienthello_iana_org.bin", false},
	{"blob_tls_clienthello_iana_org_bigsize", "tls_clienthello_iana_org_bigsize.bin", false},
	{"blob_tls_clienthello_rutracker_org_kyber", "tls_clienthello_rutracker_org_kyber.bin", false},
	{"blob_tls_clienthello_sberbank_ru", "tls_clienthello_sberbank_ru.bin", false},
	{"blob_tls_clienthello_t2_ru", "tls_clienthello_t2_ru.bin", true},
	{"blob_tls_clienthello_vk_com", "tls_clienthello_vk_com.bin", true},
	{"blob_tls_clienthello_vk_com_kyber", "tls_clienthello_vk_com_kyber.bin", false},
	{"blob_tls_clienthello_www_4pda_to", "tls_clienthello_www_4pda_to.bin", true},
	{"blob_tls_clienthello_www_google_com", "tls_clienthello_www_google_com.bin", true},
	{"blob_tls_clienthello_www_max_ru", "tls_clienthello_www_max_ru.bin", false},
	{"blob_wireguard_initiation", "wireguard_initiation.bin", false},
	{"blob_wireguard_response", "wireguard_response.bin", false},
	{"blob_zero_256", "zero_256.bin", false},
	{"blob_zero_512", "zero_512.bin", false},
	{"blob_zero_1024", "zero_1024.bin", false},
	{"blob_bgp_open", "bgp_open.bin", false},
	{"blob_bitcoin", "bitcoin.bin", false},
	{"blob_dns", "dns.bin", false},
	{"blob_dtls_serverhello", "dtls_serverhello.bin", false},
	{"blob_ntp4", "ntp4.bin", false},
	{"blob_quic2_example_com", "quic2_example_com.bin", false},
	{"blob_quic_initial_dbankcloud_ru", "quic_initial_dbankcloud_ru.bin", false},
	{"blob_rtsp_options", "rtsp_options.bin", false},
	{"blob_sip_register", "sip_register.bin", false},
	{"blob_smtp_ehlo", "smtp_ehlo.bin", false},
	{"blob_snmp_get_next_request", "snmp_get_next_request.bin", false},
	{"blob_tls_alert", "tls_alert.bin", false},
	{"blob_tls_clienthello_google_com_tlsrec", "tls_clienthello_google_com_tlsrec.bin", false},
	{"blob_tls_serverhello_google_com_tls13", "tls_serverhello_google_com_tls13.bin", false},
	{"blob_tls_clienthello_max_ru", "tls_clienthello_max_ru.bin", true},
	{"blob_ACTIVE_GAME_UDP", "ACTIVE_GAME_UDP.bin", false},
}
