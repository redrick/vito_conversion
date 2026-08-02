# frozen_string_literal: true

# Vito W447 conversion — native SketchUp builder.
#
# Reads the same spec YAML the Go tooling uses and builds real, editable
# SketchUp geometry: named groups, tags (layers) per part group, and materials
# with transparency. Nothing is imported, so everything stays native.
#
# USAGE (SketchUp Pro / Make, Ruby Console):
#
#   load '/home/redrick/Projects/vito_conversion/sketchup/vito_builder.rb'
#   Vito.build
#
# Call Vito.build again after editing the spec — it clears the previous build.
#
# SketchUp works internally in inches, so every millimetre goes through .mm.
# Coordinates match the spec: X rearward from the front axle, Y right of
# centreline, Z up from the ground.

require 'yaml'

module Vito
  SPEC_PATH = File.expand_path('../spec/vito_w447_l2_tourer_4x4.yaml', __dir__)
  ROOT_NAME = 'VITO_MODEL'

  # SketchUp gets a coarser build volume than the Go model. The Go version
  # samples every ~34mm because it costs nothing; here each band is real
  # SketchUp faces, and 12 bands already captures the arch dome well enough to
  # design against.
  BUILD_VOLUME_BANDS = 12

  COLOURS = {
    body: '#8892a0', floor: '#5b6470', arch: '#c0563f', seat: '#4a6f8a',
    ghost: '#6b7280', rail: '#d4a343', aperture: '#3f9c6d', build: '#7c5cbf',
    module: '#c8a165', envelope: '#aab3bf', exterior: '#767f8d',
    tyre: '#23262b', glass: '#2f4a5c', pillar: '#9a6b4f', under: '#4f9c8a'
  }.freeze

  STYLE = {
    'build' => [:build, 0.20],
    'constraints' => [:arch, 0.90],
    'seating' => [:seat, 0.92],
    'vehicle' => [:body, 0.16],
    'reference' => [:exterior, 0.13]
  }.freeze

  class << self
    def build(spec_path = SPEC_PATH)
      unless defined?(Sketchup)
        warn 'This script needs SketchUp. Open the Ruby Console and `load` it there.'
        return
      end

      spec = load_spec(spec_path)
      model = Sketchup.active_model
      model.start_operation('Build Vito model', true)
      begin
        clear_previous(model)
        root = model.entities.add_group
        root.name = ROOT_NAME

        floor_z = dim(spec, %w[interior floor_top_z])
        rear_x  = dim(spec, %w[interior rear_inner_x])

        exterior_body(root, spec)
        wheels(root, spec)
        interior_shell(root, spec)
        floor_slab(root, spec, floor_z, rear_x)
        glass(root, spec, floor_z)
        wheel_arches(root, spec, floor_z)
        pillars(root, spec, floor_z)
        seating(root, spec, floor_z)
        seat_rails(root, spec, floor_z)
        apertures(root, spec, floor_z)
        build_volume(root, spec, floor_z, rear_x)
        modules(root, spec, floor_z)

        model.commit_operation
        report(spec, floor_z, rear_x)
      rescue StandardError => e
        model.abort_operation
        raise e
      end
      nil
    end

    # ---------------------------------------------------------------- spec --

    def load_spec(path)
      raise "spec not found: #{path}" unless File.exist?(path)

      YAML.safe_load(File.read(path), permitted_classes: [], aliases: true)
    end

    def dim(spec, path)
      node = path.reduce(spec) { |acc, key| acc.fetch(key) }
      node.is_a?(Hash) ? node.fetch('value').to_f : node.to_f
    end

    def raw(spec, path)
      path.reduce(spec) { |acc, key| acc.fetch(key) }
    end

    # ------------------------------------------------------------- helpers --

    def clear_previous(model)
      model.entities.grep(Sketchup::Group).select { |g| g.name == ROOT_NAME }.each(&:erase!)
    end

    def pt(x, y, z)
      Geom::Point3d.new(x.mm, y.mm, z.mm)
    end

    # Mirrors a half cross-section into a closed loop. Matches the Go builder's
    # MirrorHalfProfile: centreline endpoints are not duplicated.
    def mirror_half(half)
      return [] if half.length < 2

      full = half.dup
      (half.length - 2).downto(1) { |i| full << [-half[i][0], half[i][1]] }
      full
    end

    # Interior half-width at height z, linearly interpolated. Where the profile
    # crosses a height more than once, the widest wins.
    #
    # Everything is coerced to Float first: YAML parses `z: 750` as an Integer,
    # and Ruby's integer division would truncate the interpolation factor to 0.
    def half_width_at(half, z)
      z = z.to_f
      best = 0.0
      half.each_cons(2) do |(y0, z0), (y1, z1)|
        y0 = y0.to_f
        z0 = z0.to_f
        y1 = y1.to_f
        z1 = z1.to_f
        lo = [z0, z1].min
        hi = [z0, z1].max
        next if z < lo - 1e-9 || z > hi + 1e-9

        y = if (z1 - z0).abs < 1e-9
              [y0, y1].max
            else
              y0 + ((z - z0) / (z1 - z0)) * (y1 - y0)
            end
        best = y if y > best
      end
      best
    end

    # -------------------------------------------------------- construction --

    # Axis-aligned box as a named group.
    def box(parent, name, group, x0, x1, y0, y1, z0, z1, colour: nil, alpha: nil, note: nil)
      x0, x1 = x1, x0 if x0 > x1
      y0, y1 = y1, y0 if y0 > y1
      z0, z1 = z1, z0 if z0 > z1
      return nil if (x1 - x0).abs < 0.1 || (y1 - y0).abs < 0.1 || (z1 - z0).abs < 0.1

      g = parent.entities.add_group
      face = g.entities.add_face(pt(x0, y0, z0), pt(x1, y0, z0), pt(x1, y1, z0), pt(x0, y1, z0))
      face.reverse! if face.normal.z < 0
      face.pushpull((z1 - z0).mm)
      finish(g, name, group, colour, alpha, note)
    end

    # Sweeps a closed YZ profile along X. profile is [[y, z], ...].
    def sweep_x(parent, name, group, profile, x0, x1, colour: nil, alpha: nil, note: nil)
      g = parent.entities.add_group
      face = g.entities.add_face(profile.map { |y, z| pt(x0, y, z) })
      face.reverse! if face.normal.x < 0
      face.pushpull((x1 - x0).mm)
      finish(g, name, group, colour, alpha, note)
    end

    # Sweeps a closed XZ profile along Y. profile is [[x, z], ...].
    def sweep_y(parent, name, group, profile, y0, y1, colour: nil, alpha: nil, note: nil)
      g = parent.entities.add_group
      face = g.entities.add_face(profile.map { |x, z| pt(x, y0, z) })
      face.reverse! if face.normal.y < 0
      face.pushpull((y1 - y0).mm)
      finish(g, name, group, colour, alpha, note)
    end

    # Sweeps a closed XY profile along Z. profile is [[x, y], ...].
    def sweep_z(parent, name, group, profile, z0, z1, colour: nil, alpha: nil, note: nil)
      g = parent.entities.add_group
      face = g.entities.add_face(profile.map { |x, y| pt(x, y, z0) })
      face.reverse! if face.normal.z < 0
      face.pushpull((z1 - z0).mm)
      finish(g, name, group, colour, alpha, note)
    end

    # Lofts through a list of [x, loop] stations, where every loop is the same
    # length and index i means the same landmark at every station.
    #
    # Bands are triangulated rather than quadded: consecutive stations differ,
    # so the quads between them are generally non-planar and add_face would
    # refuse them.
    def loft_x(parent, name, group, stations, colour: nil, alpha: nil, note: nil, cap: true)
      g = parent.entities.add_group
      ents = g.entities
      n = stations.first[1].length

      stations.each_cons(2) do |(xa, la), (xb, lb)|
        n.times do |i|
          j = (i + 1) % n
          a0 = pt(xa, la[i][0], la[i][1])
          a1 = pt(xa, la[j][0], la[j][1])
          b0 = pt(xb, lb[i][0], lb[i][1])
          b1 = pt(xb, lb[j][0], lb[j][1])
          safe_face(ents, a0, a1, b1)
          safe_face(ents, a0, b1, b0)
        end
      end

      if cap
        [stations.first, stations.last].each do |x, loop|
          pts = loop.map { |y, z| pt(x, y, z) }
          safe_face(ents, *pts) || pts.each_cons(2).drop(1).each do |(p1, p2)|
            safe_face(ents, pts[0], p1, p2)
          end
        end
      end

      finish(g, name, group, colour, alpha, note)
    end

    # add_face raises on degenerate input; lofts legitimately produce some where
    # a profile pinches to the centreline or a feature runs out.
    def safe_face(entities, *points)
      entities.add_face(*points)
    rescue ArgumentError, RuntimeError
      nil
    end

    def cylinder_y(parent, name, group, centre_x, centre_y, centre_z, radius, width,
                   colour: nil, alpha: nil, note: nil)
      g = parent.entities.add_group
      c = pt(centre_x, centre_y - width / 2.0, centre_z)
      edges = g.entities.add_circle(c, Geom::Vector3d.new(0, 1, 0), radius.mm, 28)
      face = g.entities.add_face(edges)
      face.reverse! if face.normal.y < 0
      face.pushpull(width.mm)
      finish(g, name, group, colour, alpha, note)
    end

    def finish(group, name, group_name, colour_key, alpha, note)
      group.name = name
      key, default_alpha = STYLE.fetch(group_name, [:body, 1.0])
      group.material = material(COLOURS.fetch(colour_key || key), alpha || default_alpha)
      group.layer = tag(group_name)
      group.set_attribute('vito', 'note', note) if note
      group.set_attribute('vito', 'group', group_name)
      group
    end

    def material(hex, alpha)
      model = Sketchup.active_model
      name = format('vito_%s_%03d', hex.delete('#'), (alpha * 100).round)
      model.materials[name] || begin
        mat = model.materials.add(name)
        mat.color = Sketchup::Color.new(hex)
        mat.alpha = alpha
        mat
      end
    end

    def tag(name)
      layers = Sketchup.active_model.layers
      layers[name] || layers.add(name)
    end

    # ---------------------------------------------------------------- data --

    def interior_stations(spec)
      raw(spec, %w[interior sections stations]).map do |st|
        [st['x'].to_f, st['points'].map { |p| [p['y'].to_f, p['z'].to_f] }]
      end
    end

    def section_at(spec, x)
      sts = interior_stations(spec)
      return sts.first[1] if x <= sts.first[0]
      return sts.last[1] if x >= sts.last[0]

      sts.each_cons(2) do |(xa, la), (xb, lb)|
        next unless x >= xa && x <= xb

        t = (x - xa) / (xb - xa)
        return la.each_with_index.map do |(y, z), i|
          [y + t * (lb[i][0] - y), z + t * (lb[i][1] - z)]
        end
      end
      sts.last[1]
    end

    # Wheel arch height above the floor at absolute x. Zero outside the arch.
    def arch_height_at(spec, x)
      pts = raw(spec, %w[wheel_arches outline_half points]).map { |p| [p['dx'].to_f, p['z'].to_f] }
      cx = dim(spec, %w[wheel_arches centre_x])
      dx = (x - cx).abs
      return 0.0 if pts.empty? || dx >= pts.last[0]

      pts.each_cons(2) do |(dx0, z0), (dx1, z1)|
        next unless dx >= dx0 && dx <= dx1
        return [z0, z1].max if (dx1 - dx0).abs < 1e-9

        return z0 + ((dx - dx0) / (dx1 - dx0)) * (z1 - z0)
      end
      0.0
    end

    def backrest_lean(seat)
      h = seat.dig('backrest_top_above_floor', 'value').to_f -
          seat.dig('cushion_top_above_floor', 'value').to_f
      h * Math.tan(seat.dig('backrest_rake_deg', 'value').to_f * Math::PI / 180)
    end

    def cushion_rear_x(seat)
      seat.dig('x_rear', 'value').to_f -
        seat.dig('backrest_thickness', 'value').to_f - backrest_lean(seat)
    end

    # The backrest measured along its own face — how far forward it reaches
    # once folded flat.
    def backrest_panel_length(seat)
      h = seat.dig('backrest_top_above_floor', 'value').to_f -
          seat.dig('cushion_top_above_floor', 'value').to_f
      h / Math.cos(seat.dig('backrest_rake_deg', 'value').to_f * Math::PI / 180)
    end

    # The fold is a RIGID ROTATION about the bottom-front edge of the panel.
    # Mirrors internal/spec: hinge, angle and folded height are all derived from
    # the upright geometry so the two builders cannot disagree.
    def fold_hinge_x(seat)
      cushion_rear_x(seat)
    end

    def fold_angle_deg(seat)
      90 + seat.dig('backrest_rake_deg', 'value').to_f
    end

    def rake_rad(seat)
      seat.dig('backrest_rake_deg', 'value').to_f * Math::PI / 180
    end

    # A panel lying flat is thickness x cos(rake) tall, not thickness.
    def folded_top_above_floor(seat)
      seat.dig('cushion_top_above_floor', 'value').to_f +
        seat.dig('backrest_thickness', 'value').to_f * Math.cos(rake_rad(seat))
    end

    def folded_rear_x(seat)
      fold_hinge_x(seat)
    end

    def folded_front_x(seat)
      fold_hinge_x(seat) - (backrest_panel_length(seat) +
        seat.dig('backrest_thickness', 'value').to_f * Math.sin(rake_rad(seat)))
    end

    # Turn a [[x, z], ...] profile about a point in the XZ plane.
    def rotate_xz(loop, px, pz, deg)
      rad = deg * Math::PI / 180
      c = Math.cos(rad)
      s = Math.sin(rad)
      loop.map do |x, z|
        dx = x - px
        dz = z - pz
        [px + (dx * c) + (dz * s), pz - (dx * s) + (dz * c)]
      end
    end

    # Free half-section at x: the interior with the arch dome carved out, as a
    # fixed-length list so it can be lofted. Mirrors the Go implementation.
    def build_profile_at(spec, x, floor_z)
      upper_samples = 6
      sec = section_at(spec, x)
      roof_z = sec.map { |_, z| z }.max
      arch_top = floor_z + arch_height_at(spec, x)
      hw_clear = dim(spec, %w[interior width_between_arches]) / 2

      clipped = lambda do |z|
        w = half_width_at(sec, z)
        z < arch_top - 1e-9 ? [w, hw_clear].min : w
      end

      out = [[0.0, floor_z], [clipped.call(floor_z), floor_z],
             [clipped.call(floor_z), arch_top], [half_width_at(sec, arch_top), arch_top]]
      (1..upper_samples).each do |i|
        z = arch_top + (roof_z - arch_top) * i / upper_samples.to_f
        out << [half_width_at(sec, z), z]
      end
      out << [0.0, roof_z]
      out
    end

    # --------------------------------------------------------------- parts --

    def exterior_body(root, spec)
      shape = raw(spec, %w[exterior shape])
      profile = shape['profile'].map { |p| [p['u'].to_f, p['v'].to_f] }
      stations = shape['stations'].map do |st|
        zb = st['z_bottom'].to_f
        h = st['z_top'].to_f - zb
        hw = st['half_width'].to_f
        [st['x'].to_f, mirror_half(profile.map { |u, v| [u * hw, zb + v * h] })]
      end
      loft_x(root, 'Body shell', 'reference', stations, colour: :exterior, alpha: 0.13,
             note: 'ILLUSTRATIVE. Overall dimensions are real; the silhouette is hand-built. ' \
                   'Measure against the interior sections, not this.')
    end

    def wheels(root, spec)
      w = raw(spec, %w[exterior wheels])
      r = w['diameter'].to_f / 2
      w['axle_x'].each do |ax|
        [-1, 1].each do |sign|
          side = sign.negative? ? 'left' : 'right'
          pos = ax.to_f.positive? ? 'rear' : 'front'
          cylinder_y(root, "Wheel (#{pos} #{side})", 'reference',
                     ax.to_f, sign * w['y_centre'].to_f, r, r, w['width'].to_f,
                     colour: :tyre, alpha: 1.0,
                     note: 'Tyre size sets ride height, which sets every Z in the spec.')
        end
      end
    end

    def interior_shell(root, spec)
      stations = interior_stations(spec).map { |x, loop| [x, mirror_half(loop)] }
      loft_x(root, 'Interior envelope', 'vehicle', stations, colour: :body, alpha: 0.16,
             note: "Lofted through #{stations.length} cross-sections. The rear is narrower " \
                   'than the middle — this is the surface to plan against.')
    end

    def floor_slab(root, spec, floor_z, rear_x)
      x0 = dim(spec, %w[seating row1 x_rear])
      stations = (0..12).map do |i|
        x = x0 + (rear_x - x0) * i / 12.0
        hw = half_width_at(section_at(spec, x), floor_z)
        [x, mirror_half([[0.0, floor_z - 6], [hw, floor_z - 6], [hw, floor_z], [0.0, floor_z]])]
      end
      loft_x(root, 'Floor surface', 'vehicle', stations, colour: :floor, alpha: 1.0,
             note: "Top face #{floor_z.round} mm above ground. Module heights measure from here.")
    end

    def glass(root, spec, floor_z)
      (raw(spec, %w[windows items]) || []).each do |w|
        sign = w['side'] == 'left' ? -1 : 1
        z0 = floor_z + w['z_from_floor'][0].to_f
        z1 = floor_z + w['z_from_floor'][1].to_f
        x0 = w['x'][0].to_f
        x1 = w['x'][1].to_f
        y_wall = half_width_at(section_at(spec, (x0 + x1) / 2), (z0 + z1) / 2) * sign
        box(root, "Glass - #{w['name']}", 'constraints', x0, x1, y_wall, y_wall + 12 * sign, z0, z1,
            colour: :glass, alpha: 0.45,
            note: 'You cannot mount to glass, and blocking it costs the light.')
      end
    end

    def wheel_arches(root, spec, floor_z)
      pts = raw(spec, %w[wheel_arches outline_half points]).map { |p| [p['dx'].to_f, p['z'].to_f] }
      cx = dim(spec, %w[wheel_arches centre_x])
      intrusion = dim(spec, %w[wheel_arches intrusion_per_side])
      apex = dim(spec, %w[wheel_arches height_above_floor])

      # Closed side-view outline: up the leading edge, over the apex, down the
      # trailing edge. The loop closes along the floor.
      outline = pts.reverse.map { |dx, z| [cx - dx, floor_z + z] } +
                pts.drop(1).map { |dx, z| [cx + dx, floor_z + z] }

      { 'right' => 1, 'left' => -1 }.each do |side, sign|
        y_outer = half_width_at(section_at(spec, cx), floor_z + apex / 2) * sign
        y_inner = y_outer - intrusion * sign
        sweep_y(root, "Wheel arch (#{side})", 'constraints', outline, y_inner, y_outer,
                colour: :arch, alpha: 0.90,
                note: "Dome, not a box: #{apex.round}mm at the apex, " \
                      "#{arch_height_at(spec, cx + 300).round}mm at 300mm forward.")
      end
    end

    def pillars(root, spec, floor_z)
      p = raw(spec, %w[pillars])
      intrusion = dim(spec, %w[pillars intrusion])
      top = floor_z + dim(spec, %w[pillars top_above_floor])
      (p['items'] || []).each do |item|
        x0 = item['x'][0].to_f
        x1 = item['x'][1].to_f
        { 'right' => 1, 'left' => -1 }.each do |side, sign|
          y_wall = half_width_at(section_at(spec, (x0 + x1) / 2), (floor_z + top) / 2) * sign
          box(root, "#{item['name']} pillar (#{side})", 'constraints',
              x0, x1, y_wall - intrusion * sign, y_wall, floor_z, top,
              colour: :pillar, alpha: 0.9,
              note: "Stands #{intrusion.round}mm proud of the trim. #{item['note']}")
        end
      end
    end

    def seating(root, spec, floor_z)
      labels = { 'row1' => 'Row 1', 'row2' => 'Row 2', 'row3' => 'Row 3 (removed)' }

      %w[row1 row2 row3].each do |key|
        seat = raw(spec, ['seating', key])
        keep = seat['keep']
        colour, alpha = keep ? [:seat, 0.92] : [:ghost, 0.22]

        zc = floor_z + seat.dig('cushion_top_above_floor', 'value').to_f
        zt = floor_z + seat.dig('backrest_top_above_floor', 'value').to_f
        crx = cushion_rear_x(seat)
        lean = backrest_lean(seat)
        thick = seat.dig('backrest_thickness', 'value').to_f
        under = seat.dig('under_seat_clear_height', 'value').to_f
        x_front = seat.dig('x_front', 'value').to_f

        centres = seat.dig('y_centres', 'values')
        slots = if centres.nil? || centres.empty?
                  hw = seat.dig('width', 'value').to_f / 2
                  [['', -hw, hw]]
                else
                  hw = seat.dig('seat_width', 'value').to_f / 2
                  names = %w[driver passenger]
                  centres.each_with_index.map do |yc, i|
                    [" #{names[i] || "seat#{i + 1}"}", yc.to_f - hw, yc.to_f + hw]
                  end
                end

        slots.each do |suffix, y_lo, y_hi|
          g = box(root, "#{labels[key]}#{suffix} - cushion", 'seating',
                  x_front, crx, y_lo, y_hi, floor_z + under, zc,
                  colour: colour, alpha: alpha,
                  note: "Cushion top #{(zc - floor_z).round}mm above the floor.")
          g&.hidden = true unless keep

          backrest = [[crx, zc], [crx + thick, zc], [crx + thick + lean, zt], [crx + lean, zt]]
          note = "#{thick.round}mm thick, leaning #{lean.round}mm. " \
                 "Rearmost point X=#{seat.dig('x_rear', 'value').round}."
          if seat['folded']
            # The SAME panel, rigidly rotated forward onto the cushion. A box
            # here would hide the volume a bed platform has to clear.
            backrest = rotate_xz(backrest, fold_hinge_x(seat), zc, -fold_angle_deg(seat))
            note = "FOLDED FLAT - #{thick.round}mm thick, top " \
                   "#{folded_top_above_floor(seat).round}mm above the floor. Rearmost point " \
                   "X=#{folded_rear_x(seat).round}, " \
                   "#{(seat.dig('x_rear', 'value').to_f - folded_rear_x(seat)).round}mm " \
                   'forward of upright.'
          end
          g = sweep_y(root, "#{labels[key]}#{suffix} - backrest", 'seating', backrest, y_lo, y_hi,
                      colour: colour, alpha: alpha, note: note)
          g&.hidden = true unless keep
        end

        next unless keep && under.positive?

        hw = if centres.nil? || centres.empty?
               seat.dig('width', 'value').to_f / 2
             else
               centres.map(&:to_f).max + seat.dig('seat_width', 'value').to_f / 2
             end
        litres = (crx - x_front) * hw * 2 * under / 1e6
        box(root, "#{labels[key]} - space underneath", 'build',
            x_front, crx, -hw, hw, floor_z, floor_z + under,
            colour: :under, alpha: 0.3,
            note: "#{litres.round} litres of usable volume under the seat.")
      end
    end

    def seat_rails(root, spec, floor_z)
      sr = raw(spec, %w[seat_rails])
      return unless sr['present']

      h = (sr['height'] || 20).to_f
      width = sr['width'].to_f
      sr['y_centres'].each do |yc|
        side = yc.negative? ? 'left' : 'right'
        box(root, "Seat rail (#{side})", 'constraints',
            sr['x_start'].to_f, sr['x_end'].to_f,
            yc - width / 2, yc + width / 2, floor_z, floor_z + h,
            colour: :rail, alpha: 1.0,
            note: 'Factory anchor point — bolt the build to these to stay reversible.')
      end
    end

    def apertures(root, spec, floor_z)
      rear_x = dim(spec, %w[interior rear_inner_x])
      rd_w = dim(spec, %w[apertures rear_doors width])
      rd_h = dim(spec, %w[apertures rear_doors height])
      sill = dim(spec, %w[apertures rear_doors sill_z])
      box(root, 'Rear door opening', 'constraints',
          rear_x, rear_x + 20, -rd_w / 2, rd_w / 2, sill, sill + rd_h,
          colour: :aperture, alpha: 0.3,
          note: "#{rd_w.round} x #{rd_h.round} mm — everything comes in through this.")

      sd = raw(spec, %w[apertures sliding_door])
      sign = sd['side'] == 'left' ? -1 : 1
      x0 = dim(spec, %w[apertures sliding_door front_edge_x])
      x1 = x0 + dim(spec, %w[apertures sliding_door width])
      h = dim(spec, %w[apertures sliding_door height])
      y_wall = half_width_at(section_at(spec, (x0 + x1) / 2), floor_z + h / 2) * sign
      box(root, 'Sliding door opening', 'constraints',
          x0, x1, y_wall, y_wall - 20 * sign, floor_z, floor_z + h,
          colour: :aperture, alpha: 0.3,
          note: "#{sd['side']} side. Row 2's seatback lines up with the rear edge.")
    end

    def build_volume(root, spec, floor_z, rear_x)
      x0 = dim(spec, %w[seating row2 x_rear])
      stations = (0..BUILD_VOLUME_BANDS).map do |i|
        x = x0 + (rear_x - x0) * i / BUILD_VOLUME_BANDS.to_f
        [x, mirror_half(build_profile_at(spec, x, floor_z))]
      end
      loft_x(root, 'Free build volume', 'build', stations, colour: :build, alpha: 0.20,
             note: "Everything actually free behind row 2: #{(rear_x - x0).round}mm long, " \
                   'with the arch domes and the rear taper carved out.')
    end

    def modules(root, spec, floor_z)
      (spec['modules'] || []).each do |m|
        x0 = m['x'][0].to_f
        x1 = m['x'][1].to_f
        y0 = m['y'][0].to_f
        y1 = m['y'][1].to_f
        z0 = floor_z + m['z_from_floor'][0].to_f
        z1 = floor_z + m['z_from_floor'][1].to_f

        case m['type']
        when 'cylinder'
          cylinder_module(root, m, x0, x1, y0, y1, z0, z1)
        when 'carcass'
          carcass_panels(m, x0, x1, y0, y1, z0, z1).each do |pl|
            box(root, "#{m['name']} - #{pl[:label]}", 'build',
                pl[:x0], pl[:x1], pl[:y0], pl[:y1], pl[:z0], pl[:z1],
                colour: :module, alpha: 1.0, note: pl[:note])
          end
        else
          box(root, m['name'], 'build', x0, x1, y0, y1, z0, z1,
              colour: :module, alpha: 1.0, note: m['note'])
        end
      end
    end

    # Inscribed in the module's box, so the box stays the honest envelope.
    def cylinder_module(root, m, x0, x1, y0, y1, z0, z1)
      axis = m['axis']
      cx = (x0 + x1) / 2.0
      cy = (y0 + y1) / 2.0
      cz = (z0 + z1) / 2.0
      a, b = case axis
             when 'x' then [y1 - y0, z1 - z0]
             when 'y' then [x1 - x0, z1 - z0]
             else [x1 - x0, y1 - y0]
             end
      r = [a, b].min / 2.0
      # A polygonal prism: SketchUp gets a real face loop, and 32 sides reads as
      # round at the scale anything in this van is drawn.
      pts = (0...32).map do |i|
        th = 2 * Math::PI * i / 32.0
        [r * Math.cos(th), r * Math.sin(th)]
      end
      case axis
      when 'x'
        sweep_x(root, m['name'], 'build', pts.map { |u, v| [cy + u, cz + v] }, x0, x1,
                colour: :module, alpha: 1.0, note: m['note'])
      when 'y'
        sweep_y(root, m['name'], 'build', pts.map { |u, v| [cx + u, cz + v] }, y0, y1,
                colour: :module, alpha: 1.0, note: m['note'])
      else
        sweep_z(root, m['name'], 'build', pts.map { |u, v| [cx + u, cy + v] }, z0, z1,
                colour: :module, alpha: 1.0, note: m['note'])
      end
    end

    # The panels you would actually cut. Mirrors carcassPanels in internal/model:
    # an OPEN face leaves no panel, and its neighbours run out to the full extent
    # rather than stopping short of a lid that was never there.
    def carcass_panels(m, x0, x1, y0, y1, z0, z1)
      t = m['thickness'].to_f
      open = m['open'] || []
      off = ->(face) { open.include?(face) ? 0.0 : t }
      iz0 = z0 + off.call('bottom')
      iz1 = z1 - off.call('top')
      iy0 = y0 + off.call('left')
      iy1 = y1 - off.call('right')
      panel = "#{t.round}mm panel"

      out = []
      add = lambda do |face, label, a|
        out << a.merge(label: label, note: panel) unless open.include?(face)
      end
      add.call('bottom', 'base', { x0: x0, x1: x1, y0: y0, y1: y1, z0: z0, z1: z0 + t })
      add.call('top', 'lid', { x0: x0, x1: x1, y0: y0, y1: y1, z0: z1 - t, z1: z1 })
      add.call('left', 'left side', { x0: x0, x1: x1, y0: y0, y1: y0 + t, z0: iz0, z1: iz1 })
      add.call('right', 'right side', { x0: x0, x1: x1, y0: y1 - t, y1: y1, z0: iz0, z1: iz1 })
      add.call('front', 'front end', { x0: x0, x1: x0 + t, y0: iy0, y1: iy1, z0: iz0, z1: iz1 })
      add.call('rear', 'rear end', { x0: x1 - t, x1: x1, y0: iy0, y1: iy1, z0: iz0, z1: iz1 })

      n = (m['divisions'] || 1).to_i
      return out if n <= 1

      ax = m['divide_axis']
      lo, hi = case ax
               when 'x' then [x0 + t, x1 - t]
               when 'y' then [y0 + t, y1 - t]
               else [z0 + t, z1 - t]
               end
      bay = (hi - lo - ((n - 1) * t)) / n.to_f
      (1...n).each do |i|
        at = lo + (i * bay) + ((i - 1) * t)
        pl = { x0: x0 + off.call('front'), x1: x1 - off.call('rear'),
               y0: iy0, y1: iy1, z0: iz0, z1: iz1 }
        case ax
        when 'x' then pl[:x0], pl[:x1] = at, at + t
        when 'y' then pl[:y0], pl[:y1] = at, at + t
        else pl[:z0], pl[:z1] = at, at + t
        end
        out << pl.merge(label: "divider #{i}",
                        note: format('%d compartments of %dmm along %s', n, bay.round, ax))
      end
      out
    end

    # --------------------------------------------------------------- report --

    def report(spec, floor_z, rear_x)
      row2_rear = dim(spec, %w[seating row2 x_rear])
      puts '--- Vito model built -------------------------------------------'
      puts format('  build length      %6d mm  (behind row 2)', (rear_x - row2_rear).round)
      puts format('  width at arches   %6d mm', dim(spec, %w[interior width_between_arches]).round)
      puts format('  floor from ground %6d mm', floor_z.round)
      counts = count_confidence(spec)
      puts format('  measured %d / published %d / derived %d / estimated %d',
                  counts['measured'], counts['published'], counts['derived'], counts['estimated'])
      puts '  Verify the estimated ones before cutting: `vito calibrate`'
      puts '  Tags: build / constraints / seating / vehicle / reference'
      puts '----------------------------------------------------------------'
    end

    def count_confidence(node, acc = Hash.new(0))
      case node
      when Hash
        if node.key?('value') && node.key?('confidence')
          acc[node['confidence']] += 1
        else
          node.each_value { |v| count_confidence(v, acc) }
        end
      when Array
        node.each { |v| count_confidence(v, acc) }
      end
      acc
    end

    def count_estimated(node)
      count_confidence(node)['estimated']
    end
  end
end

Vito.build if defined?(Sketchup) && $PROGRAM_NAME != __FILE__
