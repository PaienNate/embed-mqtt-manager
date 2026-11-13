import Vue from 'vue';
import Router from 'vue-router';

Vue.use(Router);

// Hash mode: the SPA is served under a host prefix and must not depend on
// server-side history fallbacks (redisui does the same).
export default new Router({
  mode: 'hash',
  routes: [
    { path: '/', redirect: '/recent_connections' },
    { path: '/recent_connections', name: 'Connections', component: () => import('../views/connections/index.vue') },
    { path: '/recent_connections/new', name: 'NewConnection', component: () => import('../views/connections/index.vue') },
    {
      path: '/recent_connections/:id/edit',
      name: 'EditConnection',
      component: () => import('../views/connections/index.vue'),
    },
    {
      path: '/recent_connections/:id',
      name: 'ConnectionDetails',
      component: () => import('../views/connections/index.vue'),
    },
    { path: '/settings', name: 'Settings', component: () => import('../views/settings/index.vue') },
    { path: '/about', name: 'About', component: () => import('../views/about/index.vue') },
    { path: '*', redirect: '/recent_connections' },
  ],
});
