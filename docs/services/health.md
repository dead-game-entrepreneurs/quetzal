# Health and Monitoring

`internal/service/health` answers the SDK's PingDaemon calls: Health 18/1
and Monitoring 19/1. Both take no arguments and reply with one bool (true).
`health.Register(router)` routes both and allows registered guests, because
WCC pings before it signs in. Arguments make the call fail as malformed.

Used by: World Championship Cards.
